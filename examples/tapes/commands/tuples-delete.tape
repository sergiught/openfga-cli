# examples/tapes/commands/tuples-delete.tape — `ofga tuples delete` site demo
# Regenerate: make demo && make recordings && make demo-down
Output docs/site/public/recordings/tuples-delete.webm

Require ofga

Set Shell "bash"
Set FontFamily "MesloLGM Nerd Font Mono"
Set FontSize 20
Set Width 1200
Set Height 412
Set Padding 20
Set TypingSpeed 60ms
Set Theme { "name": "ofga aurora", "background": "#0C1016", "foreground": "#E4EAEF", "cursor": "#43D9E4", "selection": "#263347", "black": "#1A2331", "red": "#FF6B85", "green": "#86EDA0", "yellow": "#FFC24B", "blue": "#6CB8F5", "magenta": "#F67FC6", "cyan": "#43D9E4", "white": "#E4EAEF", "brightBlack": "#768496", "brightRed": "#FF6B85", "brightGreen": "#86EDA0", "brightYellow": "#FFC24B", "brightBlue": "#6CB8F5", "brightMagenta": "#F67FC6", "brightCyan": "#43D9E4", "brightWhite": "#FFFFFF" }
Env PS1 "\[\e[1;36m\]❯\[\e[0m\] "

Hide
Source "examples/tapes/_setup.tape"
Type "ofga stores delete $(ofga stores list --plain | awk '/demo-tuples-delete/{print $1}') --force 2>/dev/null; true" Enter
Type "ofga stores create demo-tuples-delete --use" Enter
Type "ofga model write --file examples/model.fga" Enter
Type "ofga tuples write user:anne writer repo:acme/backend" Enter
Type "ofga tuples write user:bob reader repo:acme/backend" Enter
Type "clear" Enter
Show

Sleep 1s
Type "ofga tuples delete user:bob reader repo:acme/backend" Sleep 400ms Enter
Sleep 1s
Type "y" Sleep 400ms Enter
Sleep 2s
Type "ofga tuples read" Sleep 400ms Enter
Sleep 3s
