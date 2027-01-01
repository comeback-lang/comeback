//! The extension of Zed for comeback. Zed reads the grammar and the queries by itself; what
//! is done here is to start the language server of the compiler, `cb lsp`, to hand it the
//! settings of the user, and to start its debugger, `cb debug --dap`. Of a task that runs a
//! program it makes a session that debugs it.

use zed_extension_api::{
    self as zed, serde_json, settings::LspSettings, DebugAdapterBinary, DebugConfig, DebugRequest,
    DebugScenario, DebugTaskDefinition, LanguageServerId, Result, StartDebuggingRequestArguments,
    StartDebuggingRequestArgumentsRequest, TaskTemplate,
};

struct Comeback;

const NOT_FOUND: &str = "`cb`, the comeback compiler, is not on the PATH, and Zed can neither check nor debug .cb files. \
    Build it with `just build` in a clone of https://github.com/comeback-lang/comeback and put the folder `_OUT` on the PATH, \
    or name it in the settings of Zed: { \"lsp\": { \"comeback\": { \"binary\": { \"path\": \"/path/to/cb\", \"arguments\": [\"lsp\"] } } } }";

const NO_ATTACH: &str = "`cb debug` builds the program that it debugs and starts it: it attaches to none that runs already";

impl zed::Extension for Comeback {
    fn new() -> Self {
        Comeback
    }

    fn language_server_command(
        &mut self,
        server: &LanguageServerId,
        worktree: &zed::Worktree,
    ) -> Result<zed::Command> {
        let binary = LspSettings::for_worktree(server.as_ref(), worktree)
            .ok()
            .and_then(|settings| settings.binary);
        let (path, arguments) = match binary {
            Some(binary) => (binary.path, binary.arguments),
            None => (None, None),
        };
        Ok(zed::Command {
            command: path
                .or_else(|| worktree.which("cb"))
                .ok_or_else(|| NOT_FOUND.to_string())?,
            args: arguments.unwrap_or_else(|| vec!["lsp".to_string()]),
            // cb looks for clang on the same PATH where it reads a header of C.
            env: worktree.shell_env(),
        })
    }

    fn language_server_initialization_options(
        &mut self,
        server: &LanguageServerId,
        worktree: &zed::Worktree,
    ) -> Result<Option<serde_json::Value>> {
        let settings = LspSettings::for_worktree(server.as_ref(), worktree)?;
        Ok(settings.initialization_options.or(settings.settings))
    }

    fn language_server_workspace_configuration(
        &mut self,
        server: &LanguageServerId,
        worktree: &zed::Worktree,
    ) -> Result<Option<serde_json::Value>> {
        let settings = LspSettings::for_worktree(server.as_ref(), worktree)?;
        Ok(settings
            .settings
            .map(|settings| serde_json::json!({ "comeback": settings })))
    }

    fn get_dap_binary(
        &mut self,
        _adapter: String,
        task: DebugTaskDefinition,
        named: Option<String>,
        worktree: &zed::Worktree,
    ) -> Result<DebugAdapterBinary, String> {
        // The cb that checks the program debugs it too, unless another one is named for that.
        let checks = || {
            LspSettings::for_worktree("comeback", worktree)
                .ok()
                .and_then(|settings| settings.binary)
                .and_then(|binary| binary.path)
        };
        Ok(DebugAdapterBinary {
            command: Some(
                named
                    .or_else(checks)
                    .or_else(|| worktree.which("cb"))
                    .ok_or_else(|| NOT_FOUND.to_string())?,
            ),
            arguments: vec!["debug".to_string(), "--dap".to_string()],
            // cb looks for LLDB and for clang on the same PATH.
            envs: worktree.shell_env(),
            cwd: Some(worktree.root_path()),
            connection: None,
            request_args: StartDebuggingRequestArguments {
                configuration: task.config,
                request: StartDebuggingRequestArgumentsRequest::Launch,
            },
        })
    }

    fn dap_request_kind(
        &mut self,
        _adapter: String,
        config: serde_json::Value,
    ) -> Result<StartDebuggingRequestArgumentsRequest, String> {
        match config.get("request").and_then(|request| request.as_str()) {
            Some("attach") => Err(NO_ATTACH.to_string()),
            _ => Ok(StartDebuggingRequestArgumentsRequest::Launch),
        }
    }

    fn dap_config_to_scenario(&mut self, config: DebugConfig) -> Result<DebugScenario, String> {
        let DebugRequest::Launch(launch) = config.request else {
            return Err(NO_ATTACH.to_string());
        };
        let env: serde_json::Map<String, serde_json::Value> = launch
            .envs
            .into_iter()
            .map(|(name, value)| (name, value.into()))
            .collect();
        let mut settings = serde_json::json!({
            "request": "launch",
            "program": launch.program,
            "args": launch.args,
            "env": env,
            "stopOnEntry": config.stop_on_entry.unwrap_or(false),
        });
        if let Some(cwd) = launch.cwd {
            settings["cwd"] = cwd.into();
        }
        Ok(DebugScenario {
            label: config.label,
            adapter: config.adapter,
            build: None,
            config: settings.to_string(),
            tcp_connection: None,
        })
    }

    // Zed hands over every task of the open file, those of languages/comeback/tasks.json and those of the
    // user, before it puts a value in the place of a variable such as $ZED_FILE. `cb debug` builds the
    // program by itself, so the session has no step that builds.
    fn dap_locator_create_scenario(
        &mut self,
        _locator: String,
        task: TaskTemplate,
        label: String,
        adapter: String,
    ) -> Option<DebugScenario> {
        let [run, program, args @ ..] = task.args.as_slice() else {
            return None;
        };
        // What stands behind a flag may be its value, so a task with flags is left alone. And `cb run .` is the
        // second way to run the open program: for `cb debug` the file stands for its package.
        if adapter != "comeback" || task.command != "cb" || run != "run" || program.starts_with('-') || program == "." {
            return None;
        }
        let env: serde_json::Map<String, serde_json::Value> = task
            .env
            .into_iter()
            .map(|(name, value)| (name, value.into()))
            .collect();
        let settings = serde_json::json!({
            "request": "launch",
            "program": program,
            "args": args,
            "env": env,
            "cwd": task.cwd.unwrap_or_else(|| "$ZED_WORKTREE_ROOT".to_string()),
        });
        Some(DebugScenario {
            label: label.replacen("cb run", "cb debug", 1),
            adapter,
            build: None,
            config: settings.to_string(),
            tcp_connection: None,
        })
    }
}

zed::register_extension!(Comeback);
