# Regenerate: PATH="/tmp:$HOME/go/bin:$PATH" vhs docs/demo.tape
Output assets/demo.gif
Set FontSize 14
Set Width 1200
Set Height 700
Set Theme "Catppuccin Mocha"
Set Padding 16
Set TypingSpeed 32ms
Set Shell bash

Env PATH "/tmp:/home/ubuntu/go/bin:/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin"
Env TERM "xterm-256color"
Env COLORTERM "truecolor"

Hide
Type "bash /workspace/docs/demo-setup.sh && clear"
Enter
Sleep 1s
Show

Type "alerthush demo"
Enter
Sleep 5.5s
Type "clear"
Enter
Sleep 300ms
Type "alerthush top --demo"
Enter
Sleep 3.5s
Type "clear"
Enter
Sleep 300ms
Type "alerthush explain GlobexPodRestarts --demo --patch /tmp/demo-rules/globex.yml"
Enter
Sleep 6s
