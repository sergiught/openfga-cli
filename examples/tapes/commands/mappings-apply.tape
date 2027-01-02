# examples/tapes/commands/mappings-apply.tape — `ofga mappings apply` site demo
# Regenerate: make demo && make recordings && make demo-down
Output docs/site/public/recordings/mappings-apply.webm

Require ofga

Set Shell "bash"
Set FontFamily "MesloLGM Nerd Font Mono"
Set FontSize 20
# 1400x900: wide enough for the plan lines; the tuples tape uses 1200.
Set Width 1400
Set Height 844
Set Padding 20
Set TypingSpeed 60ms
Set Theme { "name": "ofga aurora", "background": "#0C1016", "foreground": "#E4EAEF", "cursor": "#43D9E4", "selection": "#263347", "black": "#1A2331", "red": "#FF6B85", "green": "#86EDA0", "yellow": "#FFC24B", "blue": "#6CB8F5", "magenta": "#F67FC6", "cyan": "#43D9E4", "white": "#E4EAEF", "brightBlack": "#768496", "brightRed": "#FF6B85", "brightGreen": "#86EDA0", "brightYellow": "#FFC24B", "brightBlue": "#6CB8F5", "brightMagenta": "#F67FC6", "brightCyan": "#43D9E4", "brightWhite": "#FFFFFF" }
Env PS1 "\[\e[1;36m\]❯\[\e[0m\] "

Hide
Source "examples/tapes/_setup.tape"
Type "ofga stores delete $(ofga stores list --plain | awk '/demo-mappings/{print $1}') --force 2>/dev/null; true" Enter
Type "ofga stores create demo-mappings --use" Enter
Type "ofga model write --file examples/mappings/model.fga" Enter
Type "clear" Enter
Show

Sleep 1s
Type "ofga mappings apply examples/mappings/auth0.yaml --events examples/mappings/events.jsonl" Sleep 400ms Enter
Sleep 3s
Type "y" Sleep 400ms Enter
Sleep 2s
Type "ofga tuples read" Sleep 400ms Enter
Sleep 3s
