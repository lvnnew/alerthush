# Regenerate from repo root: vhs docs/demo.tape
# Default VHS font is required so Unicode sparkline blocks render.
Output assets/demo.gif
Set FontSize 16
Set Width 1280
Set Height 800
Set Theme "Catppuccin Mocha"
Set Padding 18
Set TypingSpeed 28ms
Set Framerate 20
Set Shell bash

Env PATH "/tmp:/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin"
Env TERM "xterm-256color"
Env COLORTERM "truecolor"
Env PS1 "$ "
Env ALERTHUSH_ASCII "1"

Hide
Type "bash docs/demo-setup.sh && clear"
Enter
Sleep 1s
Show

Type "alerthush demo"
Enter
Sleep 6.5s
Type "clear"
Enter
Sleep 250ms
Type "alerthush top --demo"
Enter
Sleep 3.5s
Type "clear"
Enter
Sleep 250ms
Type "alerthush explain GlobexPodRestarts --demo --patch /tmp/demo-rules/globex.yml"
Enter
Sleep 7s
