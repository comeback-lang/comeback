package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestNeovim opens a program in Neovim, set up as editors/README.md says and by its very text: the messages of cb are
// there, a fix is made, a name is changed in two files, and the hints and the colors are shown. Neovim opens no window.
func TestNeovim(t *testing.T) {
	mode := editorsOn(t)
	neovim := editorsTool(t, mode, "CB_NEOVIM", "the program nvim")
	parser := editorsTool(t, mode, "CB_TREE_SITTER_PARSER", "the parser that is built from editors/tree-sitter")
	cb := editorsTool(t, mode, "CB_BIN", "the cb to run")
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	guide, err := os.ReadFile(filepath.Join(root, "editors", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, part, _ := strings.Cut(string(guide), "\n## Neovim\n")
	part, _, _ = strings.Cut(part, "\n## ")
	setup := ""
	for _, block := range strings.Split(part, "```lua\n")[1:] {
		code, _, _ := strings.Cut(block, "```")
		setup += code
	}
	home := t.TempDir()
	data := filepath.Join(home, "data", "nvim", "site")
	library, err := os.ReadFile(parser)
	if err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{
		filepath.Join(home, "config", "nvim", "init.lua"): setup,
		filepath.Join(home, "test.lua"):                   neovimTest,
		filepath.Join(data, "parser", "comeback.so"):      string(library),
		filepath.Join(home, "p", "cb.mod"):                "module example.com/p\ncb 0.1\n",
		filepath.Join(home, "p", "main.cb"):               "package main\n\nfunc main() {\n\txs := []int{1, 2}\n\tvar f float64 = 1.5\n\tn := keep(xs)\n\tprintln(n * f)\n}\n",
		filepath.Join(home, "p", "keep.cb"):               "package main\n\nfunc keep(xs sink []int) int {\n\treturn len(xs)\n}\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.CopyFS(filepath.Join(data, "queries", "comeback"), os.DirFS(filepath.Join(root, "editors", "tree-sitter", "queries"))); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(home, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(cb, filepath.Join(home, "bin", "cb")); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(neovim, "--headless", "-n", "-i", "NONE", "main.cb", "-c", "luafile "+filepath.Join(home, "test.lua"))
	cmd.Dir = filepath.Join(home, "p")
	cmd.Env = append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME="+filepath.Join(home, "config"), "XDG_DATA_HOME="+filepath.Join(home, "data"),
		"XDG_STATE_HOME="+filepath.Join(home, "state"), "XDG_CACHE_HOME="+filepath.Join(home, "cache"), "XDG_RUNTIME_DIR="+home,
		"PATH="+filepath.Join(home, "bin")+string(filepath.ListSeparator)+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "all of it holds") {
		t.Fatalf("Neovim: %v\n%s", err, out)
	}
}

// neovimTest runs inside Neovim. It ends it with status 1 where something does not hold.
const neovimTest = `
local function holds(what, get)
  local value
  local ok = vim.wait(20000, function()
    value = get()
    return value
  end, 20)
  if not ok then
    error('this does not hold: ' .. what)
  end
  return value
end

local function run()
  local main = vim.api.nvim_get_current_buf()
  assert(vim.bo.filetype == 'comeback', 'the type of the file is ' .. vim.bo.filetype)
  local client = holds('cb lsp is started', function()
    return vim.lsp.get_clients({ bufnr = main, name = 'comeback' })[1]
  end)
  assert(client.root_dir == vim.uv.cwd(), 'the folder is ' .. tostring(client.root_dir))

  -- The colors of the grammar, and those of the server.
  local function groups(line, column)
    local names = {}
    local seen = vim.inspect_pos(main, line, column)
    for _, one in ipairs(seen.treesitter) do
      names['@' .. one.capture] = true
    end
    for _, one in ipairs(seen.semantic_tokens) do
      names[one.opts.hl_group] = true
    end
    return names
  end
  holds('func is a keyword', function()
    vim.treesitter.get_parser(main):parse()
    return groups(2, 0)['@keyword.function']
  end)

  -- The message of cb, and its fix.
  local said = holds('the message is shown', function()
    return vim.diagnostic.get(main)[1]
  end)
  assert(said.code == 'E0401' and said.lnum == 6, vim.inspect(said))
  vim.api.nvim_win_set_cursor(0, { 7, 11 })
  vim.lsp.buf.code_action({
    apply = true,
    filter = function(action)
      return action.isPreferred
    end,
  })
  holds('the fix is made, and the message goes', function()
    return vim.api.nvim_buf_get_lines(main, 6, 7, true)[1] == '\tprintln(float64(n) * f)' and #vim.diagnostic.get(main) == 0
  end)

  -- What is given away is marked, in a hint and in its color.
  holds('the hint moved is shown', function()
    for _, one in ipairs(vim.lsp.inlay_hint.get({ bufnr = main })) do
      if one.inlay_hint.label == 'moved' then
        return true
      end
    end
  end)
  holds('xs is colored as what is given away', function()
    return groups(5, 11)['@lsp.mod.moved.comeback']
  end)

  -- A name is changed in both files.
  vim.api.nvim_win_set_cursor(0, { 6, 7 })
  vim.lsp.buf.rename('store')
  holds('the name is another one here', function()
    return vim.api.nvim_buf_get_lines(main, 5, 6, true)[1] == '\tn := store(xs)'
  end)
  local other = vim.fn.bufadd('keep.cb')
  vim.fn.bufload(other)
  holds('the name is another one there', function()
    return vim.api.nvim_buf_get_lines(other, 2, 3, true)[1] == 'func store(xs sink []int) int {'
  end)
end

local ok, why = xpcall(run, debug.traceback)
io.stdout:write(ok and 'all of it holds\n' or why .. '\n')
vim.cmd(ok and 'qall!' or 'cquit 1')
`
