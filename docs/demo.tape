# Regenerate from repo root: vhs docs/demo.tape
# ~80 cols × FontSize 24 so hero text stays readable when scaled down.
Output assets/demo.gif
Set FontSize 24
Set Width 1040
Set Height 760
Set Theme "Catppuccin Mocha"
Set Padding 20
Set TypingSpeed 34ms
Set Framerate 16
Set Shell bash

Env PATH "/tmp:/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin"
Env TERM "xterm-256color"
Env COLORTERM "truecolor"
Env PS1 "$ "
Env COLUMNS "80"
Env ALERTHUSH_ASCII "1"

Hide
Type "bash docs/demo-setup.sh && source docs/demo-scenes.sh && scene_top"
Enter
Sleep 1200ms
Show

Sleep 6.5s

Hide
Type "scene_explain"
Enter
Sleep 400ms
Show

Sleep 12s
