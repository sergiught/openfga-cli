# examples/tapes/init.tape — guided `ofga init` first-run setup demo
# Regenerate: make demo && make gifs && make demo-down
Output examples/init.gif
Output docs/site/public/recordings/init.webm

Require ofga

Set Shell "bash"
Set FontFamily "MesloLGM Nerd Font Mono"
Set FontSize 20
Set Width 1200
Set Height 1050
Set Padding 20
Set TypingSpeed 60ms
Set Theme { "name": "ofga aurora", "background": "#0C1016", "foreground": "#E4EAEF", "cursor": "#43D9E4", "selection": "#263347", "black": "#1A2331", "red": "#FF6B85", "green": "#86EDA0", "yellow": "#FFC24B", "blue": "#6CB8F5", "magenta": "#F67FC6", "cyan": "#43D9E4", "white": "#E4EAEF", "brightBlack": "#768496", "brightRed": "#FF6B85", "brightGreen": "#86EDA0", "brightYellow": "#FFC24B", "brightBlue": "#6CB8F5", "brightMagenta": "#F67FC6", "brightCyan": "#43D9E4", "brightWhite": "#FFFFFF" }
Env PS1 "\[\e[1;36m\]❯\[\e[0m\] "

# --- hidden setup: isolate config only. Unlike other tapes this does NOT
# Source _setup.tape — that would create an on-disk config and make `init`
# ask an overwrite-confirm before the guided tour even starts. `init` needs a
# fresh, empty config for its first-run tour. ---
Hide
Type "export XDG_CONFIG_HOME=$(mktemp -d)" Enter
Type "clear" Enter
Show

# --- visible demo ---
# `ofga init` runs an interactive bubbletea wizard whenever stdin/stdout are a
# real terminal — which they are under vhs — so this drives the guided tour's
# steps (Welcome, Server, Sign-in, Test, Store, Model, Review), not the plain
# flag-prompt fallback used in non-interactive shells. The keystrokes below:
# accept the default API URL, pick "OAuth2 client credentials" (two above "None",
# where the auth-method picker starts) and fill in the demo stack's real creds so the
# connection test passes green, then pick a store, keep its latest model, and
# stop at the review.
Sleep 500ms
Type "ofga init" Sleep 400ms Enter
Sleep 1.2s
Enter
Sleep 1s
Enter
Sleep 1s
Up
Sleep 300ms
Up
Sleep 500ms
Enter
Sleep 800ms
Type "demo" Sleep 300ms Enter
Sleep 500ms
Type "demo-secret" Sleep 300ms Enter
Sleep 500ms
Type "http://localhost:3000/oauth/token" Sleep 300ms Enter
Sleep 500ms
Type "https://api.openfga.local/" Sleep 300ms Enter
Sleep 500ms
Enter
Sleep 3s
Enter
Sleep 1.2s
Down Sleep 500ms
Enter
Sleep 1.2s
Enter
Sleep 2.5s
