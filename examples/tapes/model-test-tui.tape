# examples/tapes/model-test-tui.tape — explore model-test results in the
# playground TUI. `ofga model test --playground` runs the suite against the
# hermetic embedded server, then opens the playground on the Tests tab seeded
# with the workspace's world so you can drill into every result.
# Regenerate: make demo && make gifs && make demo-down
Output examples/model-test-tui.gif
Output docs/site/public/recordings/model-test-tui.webm

Require ofga

Set Shell "bash"
Set FontFamily "MesloLGM Nerd Font Mono"
Set FontSize 20
Set Width 1800
Set Height 1120
Set Padding 20
Set TypingSpeed 80ms
Set Theme { "name": "ofga aurora", "background": "#0C1016", "foreground": "#E4EAEF", "cursor": "#43D9E4", "selection": "#263347", "black": "#1A2331", "red": "#FF6B85", "green": "#86EDA0", "yellow": "#FFC24B", "blue": "#6CB8F5", "magenta": "#F67FC6", "cyan": "#43D9E4", "white": "#E4EAEF", "brightBlack": "#768496", "brightRed": "#FF6B85", "brightGreen": "#86EDA0", "brightYellow": "#FFC24B", "brightBlue": "#6CB8F5", "brightMagenta": "#F67FC6", "brightCyan": "#43D9E4", "brightWhite": "#FFFFFF" }
Env PS1 "\[\e[1;36m\]❯\[\e[0m\] "

# --- hidden setup: isolate config only; the embedded server needs no stack ---
Hide
Type "export XDG_CONFIG_HOME=$(mktemp -d)" Enter
Type "clear" Enter
Show

# --- run the suite and open the playground on the Tests tab ---
Sleep 1s
Type "ofga model test examples/model-tests --playground" Sleep 400ms Enter
Sleep 5s

# Explore the Tests tab: move through the test tree and drill into a result,
# then run the suite in the TUI (t) and show the coverage report (c).
Enter Sleep 1400ms
Down Sleep 900ms
Down Sleep 900ms
Enter Sleep 1800ms
Type "t" Sleep 3500ms
Type "c" Sleep 4000ms
