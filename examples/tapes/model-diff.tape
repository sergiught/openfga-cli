# examples/tapes/model-diff.tape — `ofga model diff` between two model files:
# breaking, changed, added and cost sections, plus the exit code CI gates on.
# File-to-file diffing never talks to a server, but `make gifs` still expects
# the demo stack: make demo && make gifs && make demo-down
Output examples/model-diff.gif
Output docs/site/public/recordings/model-diff.webm

Require ofga

Set Shell "bash"
Set FontFamily "MesloLGM Nerd Font Mono"
Set FontSize 20
Set Width 1460
Set Height 682
Set Padding 20
Set TypingSpeed 60ms
Set Theme { "name": "ofga aurora", "background": "#0C1016", "foreground": "#E4EAEF", "cursor": "#43D9E4", "selection": "#263347", "black": "#1A2331", "red": "#FF6B85", "green": "#86EDA0", "yellow": "#FFC24B", "blue": "#6CB8F5", "magenta": "#F67FC6", "cyan": "#43D9E4", "white": "#E4EAEF", "brightBlack": "#768496", "brightRed": "#FF6B85", "brightGreen": "#86EDA0", "brightYellow": "#FFC24B", "brightBlue": "#6CB8F5", "brightMagenta": "#F67FC6", "brightCyan": "#43D9E4", "brightWhite": "#FFFFFF" }
Env PS1 "\[\e[1;36m\]❯\[\e[0m\] "

Env OPENFGA_AGENT_MODE "0"

# --- hidden setup: isolate config only ---
Hide
Type "export XDG_CONFIG_HOME=$(mktemp -d)" Enter
Type "clear" Enter
Show

# --- visible demo ---
Sleep 1s
Type "ofga model diff examples/model-diff/old.fga examples/model-diff/new.fga" Sleep 400ms Enter
Sleep 2s
Type "echo exit=$?" Sleep 300ms Enter
Sleep 5s
