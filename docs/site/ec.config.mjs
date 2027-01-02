import { defineEcConfig } from '@astrojs/starlight/expressive-code';

// Code blocks in the TUI's Aurora colors (internal/theme/theme.go).
const palette = {
	dark: { text: '#E4EAEF', comment: '#8593A5', command: '#43D9E4', string: '#86EDA0', number: '#FFC24B', key: '#6CB8F5', flag: '#4FDDBF' },
	light: { text: '#16202B', comment: '#5F6B7A', command: '#007A94', string: '#1A7F37', number: '#8F6200', key: '#0A5FC2', flag: '#00796B' },
};

export default defineEcConfig({
	themes: ['github-dark', 'github-light'],
	customizeTheme: (theme) => {
		const p = palette[theme.type];
		const rule = (foreground, ...scope) => ({ scope, settings: { foreground } });
		theme.fg = p.text;
		theme.colors['editor.foreground'] = p.text;
		theme.settings.push(
			rule(p.text, 'string.unquoted', 'variable', 'meta.embedded', 'source'),
			rule(p.comment, 'comment', 'punctuation.definition.comment'),
			rule(p.string, 'string.quoted', 'string.unquoted.plain.out.yaml', 'punctuation.definition.string'),
			rule(p.number, 'constant.numeric', 'constant.language'),
			rule(p.key, 'keyword', 'storage', 'support.type.property-name', 'entity.name.tag'),
			rule(p.command, 'entity.name.function', 'entity.name.command', 'support.function'),
			rule(p.flag, 'constant.other.option', 'string.unquoted.argument constant.other.option'),
		);
		return theme;
	},
	styleOverrides: {
		borderRadius: '8px',
		borderColor: 'var(--au-line)',
		codeBackground: 'var(--au-term)',
		codeFontFamily: 'var(--sl-font-mono)',
		uiFontFamily: 'var(--sl-font-mono)',
		frames: {
			frameBoxShadowCssValue: 'none',
			editorTabBarBackground: 'var(--au-term-bar)',
			editorActiveTabBackground: 'var(--au-term)',
			editorActiveTabIndicatorTopColor: 'var(--au-accent)',
			terminalTitlebarBackground: 'var(--au-term-bar)',
			terminalTitlebarBorderBottomColor: 'var(--au-line)',
			terminalBackground: 'var(--au-term)',
			terminalTitlebarDotsForeground: 'var(--au-dot)',
			terminalTitlebarDotsOpacity: '1',
		},
	},
});
