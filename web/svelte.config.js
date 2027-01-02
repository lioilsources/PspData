import adapter from '@sveltejs/adapter-static';
import { vitePreprocess } from '@sveltejs/vite-plugin-svelte';

export default {
	preprocess: vitePreprocess(),
	kit: {
		adapter: adapter({ pages: 'build/site', assets: 'build/site', fallback: 'index.html', strict: false })
	}
};
