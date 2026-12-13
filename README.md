<p align="center">
  <img width="500" src="https://user-images.githubusercontent.com/515948/179385932-48ea38a3-3bbb-4f45-8d68-63dc076e757d.png" alt="gaze logo" />
</p>

<p align="center">
  <a href="https://github.com/wtetsu/gaze/actions?query=workflow%3ATest"><img src="https://github.com/wtetsu/gaze/workflows/Test/badge.svg" alt="Test" /></a>
  <a href="https://codecov.io/gh/wtetsu/gaze"><img src="https://codecov.io/gh/wtetsu/gaze/branch/master/graph/badge.svg" alt="codecov" /></a>
  <a href="https://pkg.go.dev/github.com/wtetsu/gaze"><img src="https://pkg.go.dev/badge/github.com/wtetsu/gaze.svg" alt="Go Reference"></a>
</p>

# 👁️Gaze: Save & Run

Focus on your code, not commands!

<img src="https://github.com/user-attachments/assets/a7be2e53-b516-419e-afea-735fa7bc095e" width="800px" />

---

😵‍💫 Rerunning commands after each edit disrupts your flow.

Let Gaze handle it!

- Save a.py -> 👁️Runs `python a.py`
- Save a.rb -> 👁️Runs `rubocop`
- Save a.go -> 👁️Runs `make build`
- Save Dockerfile -> 👁️Runs `docker build`
- And so forth...

## Installation

### Homebrew (macOS, Linux)

```
brew install gaze
```

Or, [download binary](https://github.com/wtetsu/gaze/releases) (macOS, Windows, Linux)

## Quick start

Setting up Gaze is easy.

```
# Gaze current directory
gaze .
```

Then, open your favorite editor in another terminal and start editing!

```
vi a.py
```

## Why Gaze? (Features)

Plenty of 'update-and-run' tools exist, but if you're coding, Gaze is the ideal choice — it's designed for coding flow.

- 📦 Easy to use, out-of-the-box
- ⚡ Lightning-fast response
- 🌎 Language-agnostic, editor-agnostic
- 🔧 Flexible configuration
- 📝 Also catches saves by editors that write a new file and rename it
- 🚀 Optimal parallel handling
  - See also: [Parallel handling](/doc/parallel.md)
  - <img src="doc/img/p04.png" width="300">

## 🤖 Perfect with AI Agents!

Gaze works amazingly well with AI coding agents like Claude Code! Here's how this powerful combination works:

```mermaid
flowchart LR
    subgraph cycle [" "]
        A[🤖 AI Agent] -->|edits| B[📁 Files]
        B -->|watches| C[👁️ Gaze]
        C -->|outputs| D[📊 Results<br/>Tests • Lint • Output]
        D -->|reads| A
    end
```

1. **AI Agent edits files** - Claude Code modifies your source files, configs, or data
2. **Gaze watches and runs** - Automatically executes tests, builds, linters, or data processing
3. **Results feed back** - AI Agent reads the output and continues the cycle

### Common AI + Gaze Patterns

- 🧪 **Test-driven development**: Auto-run tests as AI writes code
- 📊 **Data pipeline**: Regenerate charts/reports when AI updates data
- 🔨 **Build automation**: Rebuild projects as AI modifies source
- 🚀 **Live development**: Restart servers when AI edits configs

This combo is a game-changer for AI-assisted development! 🚀

# How to use

Gaze prioritizes ease of use with its simple invocation.

```
gaze .
```

Then, switch to another terminal and run `vi a.py`. Gaze runs a.py each time you save it.

---

Gaze at one file.

```
gaze a.py
```

---

Specify files using pattern matching (`*`, `**`, `?`, `[...]`, `{a,b}`). Quote patterns so that your shell does not expand them.

```
gaze "*.py"
```

```
gaze "src/**/*.rb"
```

```
gaze "{aaa,bbb}/*.{rb,py}"
```

---

Specify a custom command with the `-c` option.

```
gaze "src/**/*.js" -c "eslint {{file}}"
```

Commands run without a shell, so pipes, redirects and `&&` are not available. To use them, run a shell yourself (`cmd /c "..."` on Windows).

```
gaze "*.c" -c "sh -c 'make && ./a.out'"
```

---

Restart mode: stop the running command before starting it again. This is useful if you are writing a server.

```
gaze -r server.py
```

---

Stop a command that runs longer than 1000 ms. This is useful if you love infinite loops.

```
gaze -t 1000 complicated.py
```

---

Specify multiple commands within quotes, separated by newlines.

```
gaze "*.cpp" -c "gcc {{file}} -o a.out
ls -l a.out
./a.out"
```

Output when a.cpp was updated.

```
[gcc a.cpp -o a.out](1/3)

[ls -l a.out](2/3)
-rwxr-xr-x 1 user group 42155 Mar  3 00:31 a.out

[./a.out](3/3)
hello, world!
```

Gaze will not execute subsequent commands if a command exits with a non-zero status.

```
[gcc a.cpp -o a.out](1/3)
a.cpp: In function 'int main()':
a.cpp:5:28: error: expected ';' before '}' token
   printf("hello, world!\n")
                            ^
                            ;
 }
 ~
exit status 1
```

When Gaze stops a command (restart, timeout or exit), it also stops the processes the command started. On Linux and macOS, it sends SIGTERM, then SIGKILL to whatever is still running 2 seconds later. On Windows, it terminates them.

### Configuration

Gaze is language-agnostic.

For convenience, it provides default configurations for a variety of popular languages (e.g., Go, Python, Ruby, JavaScript, Rust).

```
gaze a.py
```

By default, this command is equivalent to `gaze a.py -c 'python "{{file}}"'` because the default configuration includes:

```yaml
commands:
- ext: .py
  cmd: python "{{file}}"
```

Each entry of `commands` matches files by extension (`ext`), by a regular expression on the file path (`re`), or by both. The first entry that matches is used.

You can view the default YAML configuration using `gaze -y`.

<details>
<summary>⚙️The default configuration</summary>

```yaml
commands:
- ext: .go
  cmd: go run "{{file}}"
- ext: .py
  cmd: python "{{file}}"
- ext: .rb
  cmd: ruby "{{file}}"
- ext: .js
  cmd: node "{{file}}"
- ext: .d
  cmd: dmd -run "{{file}}"
- ext: .groovy
  cmd: groovy "{{file}}"
- ext: .php
  cmd: php "{{file}}"
- ext: .java
  cmd: java "{{file}}"
- ext: .kts
  cmd: kotlinc -script "{{file}}"
- ext: .rs
  cmd: |
    rustc "{{file}}" -o"{{base0}}.out"
    ./"{{base0}}.out"
- ext: .cpp
  cmd: |
    gcc "{{file}}" -o"{{base0}}.out"
    ./"{{base0}}.out"
- ext: .ts
  cmd: |
    tsc "{{file}}" --outFile "{{base0}}.out"
    node ./"{{base0}}.out"
- ext: .zig
  cmd: zig run "{{file}}"
- re: ^Dockerfile$
  cmd: docker build -f "{{file}}" .

log:
  start: "[{{command}}]{{step}}"
  end: "({{elapsed_ms}}ms)"
```

</details>

---

To customize your configuration, create your own configuration file:

```
gaze -y > ~/.gaze.yml
vi ~/.gaze.yml
```

Gaze searches for a configuration file in the following order:

1. A file specified by the `-f` option
1. `~/.config/gaze/gaze.yml` (or `gaze.yaml`)
1. `~/.gaze.yml` (or `.gaze.yaml`)
1. The default configuration

### Options

```
Usage: gaze [options] <file or pattern>...

Options:
  -c <command>    Command(s) to run when files change.
  -r              Restart mode: stop the running command before starting it again.
  -t <time_ms>    Timeout (ms): stop the command if it runs longer than this.
  -w <num>        Maximum number of directories to watch (default: 10000, 100 on macOS).
  -f <file>       Path to a YAML configuration file.
  -v              Verbose mode: show additional information.
  -q              Quiet mode: suppress normal output.
  -y              Show the default YAML configuration.
  -h              Show help.
  --color <mode>  Set color mode (0: plain, 1: colorful). NO_COLOR also turns colors off.
  --version       Show version information.

Examples:
  gaze .
  gaze main.go
  gaze a.rb b.rb
  gaze -c make "**/*.c"
  gaze -c "eslint {{file}}" "src/**/*.js"
  gaze -r server.py
  gaze -t 1000 complicated.py

For more information: https://github.com/wtetsu/gaze
```

### Command format

You can use [Mustache](<https://en.wikipedia.org/wiki/Mustache_(template_system)>) templates in your commands. Paths use forward slashes (`/`) on every OS.

```
gaze -c "echo {{file}} {{ext}} {{abs}}" .
```

| Parameter   | Example (src/mod1/main.test.py) | Description                                  |
| ----------- | ------------------------------- | -------------------------------------------- |
| `{{file}}`  | src/mod1/main.test.py           | The file path                                |
| `{{ext}}`   | .py                             | The extension                                |
| `{{base}}`  | main.test.py                    | The file name                                |
| `{{base0}}` | main                            | The file name up to the first dot            |
| `{{base1}}` | main.test                       | The file name up to the second dot           |
| `{{base2}}` | main.test.py                    | The file name up to the third dot            |
| `{{dir}}`   | src/mod1                        | The directory                                |
| `{{abs}}`   | /my/proj/src/mod1/main.test.py  | The absolute path                            |

The `log` section of the configuration uses `{{command}}`, `{{step}}` (such as `(1/3)`) and `{{elapsed_ms}}`.


# Third-party data

- Great Go libraries
  - See [go.mod](https://github.com/wtetsu/gaze/blob/master/go.mod) and license.zip in [the releases](https://github.com/wtetsu/gaze/releases)
