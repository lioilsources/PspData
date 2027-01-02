<script lang="ts">
	import { page } from '$app/state';
	import { get, czDate, kindText, reasonText, local } from '$lib/api';
	import Verdict from '$lib/Verdict.svelte';

	let s = $state<any>(null);
	let speech = $state('');
	let error = $state('');

	$effect(() => {
		const id = page.params.id;
		get<any>('/v1/statements/' + id)
			.then(async (r) => {
				s = r;
				// the speech text comes from the evidence page (plain HTML, same origin)
				const html = await (await fetch(`/d/speech/${r.psp.speech_id}`)).text();
				const doc = new DOMParser().parseFromString(html, 'text/html');
				speech = [...doc.querySelectorAll('p')].slice(1, -1).map((p) => p.textContent ?? '').join('\n');
			})
			.catch((e) => (error = e.message));
	});

	const context = $derived.by(() => {
		if (!s || !speech) return null;
		const chars = [...speech];
		const a = s.psp.span.start, b = s.psp.span.end;
		const from = Math.max(0, a - 600), to = Math.min(chars.length, b + 600);
		return { before: (from > 0 ? '… ' : '') + chars.slice(from, a).join(''), quote: chars.slice(a, b).join(''), after: chars.slice(b, to).join('') + (to < chars.length ? ' …' : '') };
	});
	const reportURL = $derived(s ? `mailto:?subject=${encodeURIComponent('Chyba ve výroku ' + s.id)}` : '');
</script>

{#if error}<p role="alert">{error}</p>{/if}
{#if s}
	<p class="muted">{s.psp.speaker}{s.psp.club ? `, ${s.psp.club}` : ''}, {czDate(s.psp.date)}, {kindText[s.kind] ?? s.kind}</p>
	<h1 class="claim">{s.claim}</h1>
	{#if s.verdict}
		<section class="verdict">
			<Verdict label={s.verdict.label} />
			{#if s.verdict.reason}<p class="muted">{reasonText[s.verdict.reason] ?? s.verdict.reason}</p>{/if}
			{#each s.verdict.evidence ?? [] as ev}
				<p>Ze záznamů Sněmovny: <q>{ev.quote}</q> <a href={local(ev.url)} data-sveltekit-reload>stránka důkazu</a>, <a href={ev.psp?.source_url}>originál</a></p>
			{/each}
			<p class="muted small">Metoda {s.verdict.method}.</p>
		</section>
	{:else if s.class === 'B'}
		<p class="muted">Fakt mimo záznamy Sněmovny. Neověřujeme ho.</p>
	{/if}

	<h2>V kontextu projevu</h2>
	{#if context}
		<div class="steno">{context.before}<mark>{context.quote}</mark>{context.after}</div>
	{:else}
		<blockquote><mark>{s.quote}</mark></blockquote>
	{/if}
	<p class="links">
		<a href="/d/speech/{s.psp.speech_id}" data-sveltekit-reload>celý projev</a>
		<a href={s.psp.source_url}>stenozáznam na psp.cz</a>
		{#if s.psp.audio_window}<span class="muted">zvuk: okno {s.psp.audio_window}</span>{/if}
		{#if s.psp.id_tisk}<span class="muted">tisk v databázi {s.psp.id_tisk}</span>{/if}
	</p>

	{#if s.psp.history?.length > 1}
		<h2>Historie zpracování</h2>
		<table><tbody>{#each s.psp.history as h}<tr><td>běh {h.run_id}</td><td><Verdict label={h.label} /></td><td class="muted">{h.superseded_by ? 'nahrazeno' : 'platné'}</td></tr>{/each}</tbody></table>
	{/if}
	<p><a href={reportURL}>Nahlásit chybu</a></p>
{/if}

<style>
	.claim { font-family: var(--serif); font-weight: 600; max-width: 34ch; }
	.verdict { margin: 1rem 0; padding-left: 1rem; border-left: 3px solid var(--rule); }
	.steno { white-space: pre-wrap; max-width: 68ch; }
	.links { display: flex; flex-wrap: wrap; gap: 1rem; font-size: 0.9rem; }
	.small { font-size: 0.85rem; }
</style>
