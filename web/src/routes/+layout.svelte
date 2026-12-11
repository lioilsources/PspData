<script lang="ts">
	import '../app.css';
	import { page } from '$app/state';
	let { children } = $props();
	const nav = [
		['/', 'Přehled'],
		['/hledat', 'Kdo co řekl'],
		['/vyroky', 'Výroky'],
		['/kluby', 'Kluby'],
		['/metodika', 'Metodika'],
		['/stav', 'Stav dat']
	];
</script>

<header>
	<a class="home" href="/">Sněmovní záznam</a>
	<nav aria-label="Hlavní">
		{#each nav as [href, text]}
			<a {href} aria-current={page.url.pathname === href ? 'page' : undefined}>{text}</a>
		{/each}
	</nav>
</header>
<main>{@render children()}</main>
<footer>
	<p>Zdroj: Poslanecká sněmovna PČR, otevřená data psp.cz. Stránka nepoužívá cookies ani sledování.
		Štítky jsou výsledkem automatického zpracování; <a href="/metodika">jak vznikají a jak přesné jsou</a>.</p>
</footer>

<style>
	header { display: flex; flex-wrap: wrap; gap: 0.4rem 2rem; align-items: baseline; padding: 1.1rem clamp(1rem, 4vw, 3rem); border-bottom: 1px solid var(--rule); }
	.home { font-family: var(--serif); font-size: 1.3rem; color: var(--ink); text-decoration: none; font-weight: 700; }
	nav { display: flex; flex-wrap: wrap; gap: 0.2rem 1.1rem; }
	nav a { color: var(--ink-2); text-decoration: none; padding: 0.2rem 0; }
	nav a[aria-current='page'] { color: var(--ink); border-bottom: 2px solid var(--ink); }
	main { padding: 1.6rem clamp(1rem, 4vw, 3rem) 3rem; max-width: 64rem; }
	footer { padding: 1rem clamp(1rem, 4vw, 3rem) 2rem; border-top: 1px solid var(--rule); color: var(--ink-2); font-size: 0.9rem; }
</style>
