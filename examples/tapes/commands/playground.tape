# examples/tapes/commands/playground.tape — `ofga playground` site demo
# Sandbox tour: no server needed. Regenerate: make recordings (or vhs this file with ./bin on PATH)
Output docs/site/public/recordings/playground.webm

Require ofga

Set Shell "bash"
Set FontFamily "MesloLGM Nerd Font Mono"
Set FontSize 20
Set Width 1600
Set Height 900
Set Padding 20
Set TypingSpeed 60ms
Set Theme { "name": "ofga aurora", "background": "#0C1016", "foreground": "#E4EAEF", "cursor": "#43D9E4", "selection": "#263347", "black": "#1A2331", "red": "#FF6B85", "green": "#86EDA0", "yellow": "#FFC24B", "blue": "#6CB8F5", "magenta": "#F67FC6", "cyan": "#43D9E4", "white": "#E4EAEF", "brightBlack": "#768496", "brightRed": "#FF6B85", "brightGreen": "#86EDA0", "brightYellow": "#FFC24B", "brightBlue": "#6CB8F5", "brightMagenta": "#F67FC6", "brightCyan": "#43D9E4", "brightWhite": "#FFFFFF" }
Env PS1 "\[\e[1;36m\]❯\[\e[0m\] "

# Isolate: never touch the real config or the real playground database.
# (Env must come AFTER the Set block, or vhs 0.12.1 drops the height to 600px.)
Env OPENFGA_AGENT_MODE "0"
Env OPENFGA_CONFIG "/tmp/ofga-tape-playground/config.toml"
Env OPENFGA_PLAYGROUND_DB "/tmp/ofga-tape-playground/playground.db"

# The recording opens on the playground, not on an empty prompt.
Hide
Type "ofga playground" Enter
Sleep 4s
Show
Sleep 1500ms

# Stores: seven samples are preloaded. Open github, which lands on its model.
Type "2" Sleep 1500ms
Enter Sleep 2500ms

# Open a type to see what gives each relation.
Enter Sleep 2s
Down Sleep 1500ms
Escape Sleep 800ms

# Tuples: the selected one is drawn, with the other tuples on its object.
Type "4" Sleep 2s
Down Sleep 1s
Down Sleep 2s

# Tests: the sample's own test suite.
Type "8" Sleep 1500ms
Type "t" Sleep 3500ms
Escape Sleep 500ms

# Tuple Queries: is charles an admin of the repo, through team membership?
# The answer draws the path that grants it. It is the last stop, so it is also the still.
Type "6" Sleep 1500ms
Type "user:charles" Sleep 300ms
Enter Sleep 300ms
Type "admin" Sleep 300ms
Enter Sleep 300ms
Type "repo:openfga/openfga" Sleep 300ms
Ctrl+S Sleep 5s

# Leave the panel, then quit. Browsing and checking change nothing, so quitting
# asks nothing.
Hide
Escape Sleep 500ms
Type "q"
Sleep 1s
