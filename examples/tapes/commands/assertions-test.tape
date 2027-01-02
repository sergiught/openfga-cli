# examples/tapes/commands/assertions-test.tape — `ofga assertions test` site demo
# Regenerate: make demo && make recordings && make demo-down
Output docs/site/public/recordings/assertions-test.webm

Require ofga

Set Shell "bash"
Set FontFamily "MesloLGM Nerd Font Mono"
Set FontSize 20
Set Width 1200
Set Height 250
Set Padding 20
Set TypingSpeed 60ms
Set Theme { "name": "ofga aurora", "background": "#0C1016", "foreground": "#E4EAEF", "cursor": "#43D9E4", "selection": "#263347", "black": "#1A2331", "red": "#FF6B85", "green": "#86EDA0", "yellow": "#FFC24B", "blue": "#6CB8F5", "magenta": "#F67FC6", "cyan": "#43D9E4", "white": "#E4EAEF", "brightBlack": "#768496", "brightRed": "#FF6B85", "brightGreen": "#86EDA0", "brightYellow": "#FFC24B", "brightBlue": "#6CB8F5", "brightMagenta": "#F67FC6", "brightCyan": "#43D9E4", "brightWhite": "#FFFFFF" }
Env PS1 "\[\e[1;36m\]❯\[\e[0m\] "

Hide
Source "examples/tapes/_setup.tape"
Type "ofga stores delete $(ofga stores list --plain | awk '/demo-assertions-test/{print $1}') --force 2>/dev/null; true" Enter
Type "ofga stores create demo-assertions-test --use" Enter
Type "ofga model write --file examples/model.fga" Enter
Type "ofga tuples write user:anne writer repo:acme/backend" Enter
Type `printf '[{"tuple_key":{"user":"user:anne","relation":"writer","object":"repo:acme/backend"},"expectation":true},{"tuple_key":{"user":"user:bob","relation":"admin","object":"repo:acme/backend"},"expectation":false}]' > /tmp/demo-assertions.json` Enter
Type "ofga assertions write --file /tmp/demo-assertions.json --force" Enter
Type "clear" Enter
Show

Sleep 1s
Type "ofga assertions test" Sleep 400ms Enter
Sleep 3s
