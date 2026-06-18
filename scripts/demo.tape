# demo.tape — generates the README hero GIF for firstrun.
#
# Render it with VHS (https://github.com/charmbracelet/vhs):
#
#     go install github.com/charmbracelet/vhs@latest
#     make build                 # so ./bin/firstrun exists
#     vhs scripts/demo.tape      # writes docs/demo.gif
#
# The demo deletes nothing real: it builds a throwaway project, then shows
# firstrun previewing `rm -rf` on it under the live tracer — every deletion
# blocked — and proves the files are still there afterward.

Output docs/demo.gif

Set Shell "bash"
Set FontSize 18
Set Width 1240
Set Height 760
Set Padding 24
Set Theme "Catppuccin Mocha"

# --- setup (hidden) ---
Hide
Type "export PATH=$PWD/bin:$PATH" Enter
Type "tmp=$(mktemp -d)/my-project && mkdir -p $tmp/src && echo 'precious' > $tmp/src/app.go && echo 'config' > $tmp/.env && cd $tmp" Enter
Type "clear" Enter
Show

# --- the story ---
Type "# A repo I care about. Now I run a scary cleanup I copied from somewhere..."
Sleep 2s
Enter

Type "firstrun explain --trace --no-ai -c 'rm -rf .'"
Sleep 1s
Enter
Sleep 5s

Type "# Every delete was BLOCKED. Are my files still here?"
Sleep 2s
Enter

Type "ls -la && cat src/app.go"
Sleep 1s
Enter
Sleep 4s
