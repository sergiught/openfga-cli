# examples/tapes/commands/mappings.tape — `ofga mappings` workspace site demo
# Regenerate: make demo && make recordings && make demo-down
#
# Runs on a temp copy of examples/mappings and never saves or applies: the
# Apply pane only plans. The window is larger than the other command tapes so
# the workspace shows the preview beside the Rules pane.
Output docs/site/public/recordings/mappings.webm

Require ofga

Set Shell "bash"
Set FontFamily "MesloLGM Nerd Font Mono"
Set FontSize 20
Set Width 2000
Set Height 1100
Set Padding 20
Set TypingSpeed 60ms
Set Theme { "name": "ofga aurora", "background": "#0C1016", "foreground": "#E4EAEF", "cursor": "#43D9E4", "selection": "#263347", "black": "#1A2331", "red": "#FF6B85", "green": "#86EDA0", "yellow": "#FFC24B", "blue": "#6CB8F5", "magenta": "#F67FC6", "cyan": "#43D9E4", "white": "#E4EAEF", "brightBlack": "#768496", "brightRed": "#FF6B85", "brightGreen": "#86EDA0", "brightYellow": "#FFC24B", "brightBlue": "#6CB8F5", "brightMagenta": "#F67FC6", "brightCyan": "#43D9E4", "brightWhite": "#FFFFFF" }
Env PS1 "\[\e[1;36m\]❯\[\e[0m\] "

Hide
Source "examples/tapes/_setup.tape"
Type "ofga stores delete $(ofga stores list --plain | awk '/demo-mappings/{print $1}') --force 2>/dev/null; true" Enter
Type "ofga stores create demo-mappings --use" Enter
Type "ofga model write --file examples/mappings/model.fga" Enter
Type `cd "$(mktemp -d)" && cp "$OLDPWD"/examples/mappings/* .` Enter
Type "clear" Enter
Type "ofga mappings" Enter
Sleep 2s
Show

# Start screen: auth0.yaml is the first file found here.
Sleep 1500ms
Enter Sleep 2s

# Rules: model.fga, the file beside the mapping, is used without asking. Open
# the first rule; the preview shows the tuples its sample makes.
Enter Sleep 3s

# Check, then Tests.
Type "2" Sleep 2500ms
Type "3" Sleep 2500ms

# Apply: select the first four events, plan them, and stop at the plan.
Type "4" Sleep 2s
Space Sleep 400ms
Down Space Sleep 400ms
Down Space Sleep 400ms
Down Space Sleep 800ms
Type "p" Sleep 3500ms
Hide
Escape Sleep 1s
Type "q" Sleep 1500ms
