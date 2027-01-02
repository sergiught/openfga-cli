// @ts-check
import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';
import starlightLinksValidator from 'starlight-links-validator';
import starlightLlmsTxt from 'starlight-llms-txt';

// https://astro.build/config
export default defineConfig({
	site: 'https://sergiught.github.io',
	base: '/openfga-cli',
	integrations: [
		starlight({
			title: 'ofga',
			description: 'A modern CLI & TUI for OpenFGA.',
			social: [
				{ icon: 'github', label: 'GitHub', href: 'https://github.com/sergiught/openfga-cli' },
			],
			customCss: ['./src/styles/custom.css', './src/styles/home.css'],
			components: { Header: './src/components/Header.astro', Hero: './src/components/Hero.astro' },
			editLink: {
				baseUrl: 'https://github.com/sergiught/openfga-cli/edit/main/docs/site/',
			},
			sidebar: [
				// Guides are grouped by hand: add a new one here too (a tools/docgen test checks it).
				{ label: 'Get started', items: ['guide/installation', 'guide/configuration', 'guide/authentication', 'guide/tui'] },
				{ label: 'Models', items: ['guide/model-testing', 'guide/model-optimizer'] },
				{
					label: 'Sync tuples',
					items: ['guide/mappings', 'guide/mappings-drift-backfill', 'guide/mappings-drift-backfill-details', 'guide/relationship-sync'],
				},
				{ label: 'Automate', items: ['guide/scripting', 'guide/recipes', 'guide/output-schemas', 'guide/ai-agents'] },
				{ label: 'Help', items: ['guide/troubleshooting'] },
				{ label: 'Commands', items: [{ autogenerate: { directory: 'reference', collapsed: true } }] },
			],
			// Relative links (../foo/) are deliberate (base-path robust); this plugin can only
			// ban or ignore them, not resolution-check them. tools/docgen tests do that instead.
			plugins: [starlightLinksValidator({ errorOnRelativeLinks: false }), starlightLlmsTxt()],
			head: [
				{
					tag: 'meta',
					attrs: { property: 'og:image', content: 'https://sergiught.github.io/openfga-cli/og.png' },
				},
				{
					tag: 'meta',
					attrs: { name: 'twitter:card', content: 'summary_large_image' },
				},
			],
		}),
	],
});
