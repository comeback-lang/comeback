//! The extension of Zed for comeback. Zed reads the grammar and the queries by itself; what
//! is done here is to start the language server of the compiler, `cb lsp`, and to hand it
//! the settings of the user.

use zed_extension_api::{self as zed, serde_json, settings::LspSettings, LanguageServerId, Result};

struct Comeback;

const NOT_FOUND: &str = "`cb`, the comeback compiler, is not on the PATH, so .cb files are not checked. \
    Build it with `just build` in a clone of https://github.com/comeback-lang/comeback and put the folder `_OUT` on the PATH, \
    or name it in the settings of Zed: { \"lsp\": { \"comeback\": { \"binary\": { \"path\": \"/path/to/cb\" } } } }";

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
}

zed::register_extension!(Comeback);
