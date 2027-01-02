import fs from 'node:fs';
import path from 'node:path';

// Read at build time. Not a JSON import: Vite's dev server blocks files
// outside the project root, and both npm scripts run in docs/site.
export function siteVersion(): string {
	const file = path.resolve(process.cwd(), '../../.release-please-manifest.json');
	return `v${JSON.parse(fs.readFileSync(file, 'utf8'))['.']}`;
}
