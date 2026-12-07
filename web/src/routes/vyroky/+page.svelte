<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { get, czDate, kindText } from '$lib/api';
	import Verdict from '$lib/Verdict.svelte';

	type St = { id: string; claim: string; quote: string; kind: string; class: string | null; verdict: any; psp: any };
	let list = $state<St[]>([]);
	let next = $state('');
	let error = $state('');
	let clubs = $state<{ id_klub: number; zkratka: string; obdobi: string }[]>([]);
	const params = $derived(page.url.searchParams);

	async function load(cursor = '') {
		const p = new URLSearchParams(params);
		if (cursor) p.set('cursor', cursor);
		try {
			const r = await get<{ statements: St[]; next_cursor: string }>('/v1/statements?' + p);
			list = cursor ? [...list, ...r.statements] : r.statements;
			next = r.next_cursor;
		} catch (e: any) {
			error = e.message;
		}
	}
	$effect(() => {
		params.toString();
		load();
	});
	$effect(() => {
		get<{ clubs: typeof clubs }>('/v1/clubs').then((r) => (clubs = r.clubs)).catch(() => {});
	});

	function setFilter(k: string, v: string) {
		const p = new URLSearchParams(params);
		if (v) p.set(k, v);
		else p.delete(k);
		goto('?' + p.toString(), { keepFocus: true });
	}
</script>

<h1>Výroky</h1>
<p class="muted">Výroky vybrané z projevů automaticky. U výroků o dění ve Sněmovně je porovnání se záznamy; ostatní fakta neověřujeme.</p>

<div class="filters">
	<label>Druh
		<select value={params.get('class') ?? ''} onchange={(e) => setFilter('class', e.currentTarget.value)}>
			<option value="">všechny</option>
			<option value="A">ověřitelné ze záznamů Sněmovny</option>
			<option value="B">jiná fakta</option>
		</select>
	</label>
	<label>Výsledek
		<select value={params.get('label') ?? ''} onchange={(e) => setFilter('label', e.currentTarget.value)}>
			<option value="">jakýkoli</option>
			<option value="supported">odpovídá záznamům</option>
			<option value="refuted">záznamům odporuje</option>
			<option value="unverifiable">nelze ověřit</option>
		</select>
	</label>
	<label>Klub
		<select value={params.get('id_klub') ?? ''} onchange={(e) => setFilter('id_klub', e.currentTarget.value)}>
			<option value="">všechny</option>
			{#each clubs as c}<option value={String(c.id_klub)}>{c.zkratka} ({c.obdobi})</option>{/each}
		</select>
	</label>
	<label>Od<input type="date" value={params.get('od') ?? ''} onchange={(e) => setFilter('od', e.currentTarget.value)} /></label>
	<label>Do<input type="date" value={params.get('do') ?? ''} onchange={(e) => setFilter('do', e.currentTarget.value)} /></label>
</div>

{#if error}<p role="alert">{error}</p>{/if}
{#if list.length === 0 && !error}
	<p>Pro tento výběr nejsou žádné výroky. Zkuste uvolnit filtry.</p>
{/if}
<ol class="list">
	{#each list as s}
		<li>
			<div class="who">
				<strong>{s.psp.speaker}</strong>
				{#if s.psp.club}<span class="muted">{s.psp.club}</span>{/if}
				<span class="muted num">{czDate(s.psp.date)}</span>
			</div>
			<div>
				<p class="claim"><a href="/vyrok/{s.id}">{s.claim}</a></p>
				<p class="meta">
					<span class="muted">{kindText[s.kind] ?? s.kind}</span>
					{#if s.verdict}<Verdict label={s.verdict.label} />{/if}
				</p>
			</div>
		</li>
	{/each}
</ol>
{#if next}<button onclick={() => load(next)}>Načíst další</button>{/if}

<style>
	.filters { display: flex; flex-wrap: wrap; gap: 0.8rem 1.2rem; margin: 1.2rem 0; }
	label { display: flex; flex-direction: column; gap: 0.2rem; font-size: 0.9rem; color: var(--ink-2); }
	.list { list-style: none; padding: 0; margin: 0 0 1rem; }
	.list li { display: grid; grid-template-columns: var(--margin) 1fr; gap: 1.2rem; padding: 0.9rem 0; border-bottom: 1px solid var(--rule); }
	.who { display: flex; flex-direction: column; font-size: 0.92rem; }
	.claim { margin: 0; font-family: var(--serif); font-size: 1.05rem; }
	.claim a { color: var(--ink); text-decoration: none; }
	.claim a:hover { text-decoration: underline; }
	.meta { display: flex; gap: 1rem; margin: 0.3rem 0 0; font-size: 0.88rem; }
	@media (max-width: 640px) { .list li { grid-template-columns: 1fr; gap: 0.3rem; } .who { flex-direction: row; gap: 0.6rem; } }
</style>
