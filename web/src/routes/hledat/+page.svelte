<script lang="ts">
	import { get, post, czDate, local } from '$lib/api';

	type Hit = { kind: string; url: string; source_url: string; title: string; published: string; snippet: string; psp: any };
	let tab = $state<'search' | 'quote'>('search');
	let q = $state('');
	let od = $state('');
	let doo = $state('');
	let hits = $state<Hit[] | null>(null);
	let quote = $state('');
	let qres = $state<any>(null);
	let error = $state('');
	let busy = $state(false);

	async function search(e: Event) {
		e.preventDefault();
		error = '';
		busy = true;
		const p = new URLSearchParams({ q, limit: '20', kind: 'all' });
		if (od) p.set('od', od);
		if (doo) p.set('do', doo);
		try {
			hits = (await get<{ hits: Hit[] }>('/v1/search?' + p)).hits;
		} catch (err: any) {
			error = err.message;
		}
		busy = false;
	}

	async function check(e: Event) {
		e.preventDefault();
		error = '';
		busy = true;
		try {
			qres = await post('/v1/quote', { quote });
		} catch (err: any) {
			error = err.message;
		}
		busy = false;
	}

	const matchText: Record<string, string> = {
		exact: 'Citát je ve stenozáznamu doslova.',
		found: 'Citát je ve stenozáznamu s drobnými odchylkami.',
		partial: 'Ve stenozáznamu je jen část citátu.',
		not_found: 'Citát se v archivu nepodařilo najít. To neznamená, že nezazněl: nelze ho ověřit.'
	};
</script>

<h1>Kdo co řekl</h1>
<div class="tabs" role="tablist">
	<button role="tab" class:on={tab === 'search'} aria-selected={tab === 'search'} onclick={() => (tab = 'search')}>Hledat v projevech</button>
	<button role="tab" class:on={tab === 'quote'} aria-selected={tab === 'quote'} onclick={() => (tab = 'quote')}>Ověřit citát</button>
</div>

{#if tab === 'search'}
	<form onsubmit={search}>
		<label class="grow">Slova z projevu<input type="search" bind:value={q} placeholder="např. státní rozpočet na rok 2024" required /></label>
		<label>Od<input type="date" bind:value={od} /></label>
		<label>Do<input type="date" bind:value={doo} /></label>
		<button disabled={busy}>Hledat</button>
	</form>
	{#if error}<p role="alert">{error}</p>{/if}
	{#if hits}
		{#if hits.length === 0}
			<p>Nic nenalezeno. Zkuste méně slov nebo jiný tvar.</p>
		{:else}
			<ol class="hits">
				{#each hits as h}
					<li>
						<div class="who">
							{#if h.kind === 'speech'}
								<strong>{h.psp.speaker}</strong>
								{#if h.psp.klub}<span class="muted">{h.psp.klub}</span>{/if}
								<span class="muted num">{czDate(h.published)}</span>
							{:else}
								<strong>{h.kind === 'print' ? 'Tisk' : 'Hlasování'}</strong>
							{/if}
						</div>
						<div>
							<blockquote>{h.snippet}</blockquote>
							<p class="links">
								<a href={local(h.url)} data-sveltekit-reload>{h.kind === 'speech' ? 'celý projev' : 'stránka důkazu'}</a>
								<a href={h.source_url}>originál na psp.cz</a>
								{#if h.psp?.audio_window}<span class="muted">zvuk: okno {h.psp.audio_window}</span>{/if}
								{#if h.psp?.id_tisk && h.psp?.obdobi}<span class="muted">k tisku</span>{/if}
							</p>
						</div>
					</li>
				{/each}
			</ol>
		{/if}
	{/if}
{:else}
	<form onsubmit={check} class="col">
		<label>Citát, jak ho někdo uvádí<textarea rows="4" bind:value={quote} required></textarea></label>
		<button disabled={busy}>Ověřit ve stenozáznamech</button>
	</form>
	{#if error}<p role="alert">{error}</p>{/if}
	{#if qres}
		<section class="result">
			<p><strong>{matchText[qres.match]}</strong></p>
			{#if qres.speech}
				<p>{qres.speech.speaker}{qres.speech.club ? ` (${qres.speech.club})` : ''}, {czDate(qres.speech.date)}</p>
				<blockquote><mark>{qres.span.quote}</mark></blockquote>
				{#if qres.diff && qres.match !== 'exact'}
					<p class="diff">
						{#each qres.diff as d}
							{#if d.same}<span>{d.quote} </span>{:else}<del>{d.quote ?? ''}</del> <ins>{d.archive ?? ''}</ins> {/if}
						{/each}
					</p>
				{/if}
				<p class="links"><a href={local(qres.speech.url)} data-sveltekit-reload>celý projev</a><a href={qres.speech.source_url}>originál na psp.cz</a>
					{#if qres.audio}<a href={qres.audio.index_url}>zvukový záznam, okno {qres.audio.window}</a>{/if}</p>
			{/if}
			{#if qres.not_in_archive?.length}
				<p class="muted">Archiv nepokrývá: {qres.not_in_archive.join(', ')}.</p>
			{/if}
		</section>
	{/if}
{/if}

<style>
	.tabs { display: flex; gap: 1.2rem; margin: 1rem 0 1.2rem; border-bottom: 1px solid var(--rule); }
	.tabs button { background: none; color: var(--ink-2); padding: 0.4rem 0; border-radius: 0; }
	.tabs button.on { color: var(--ink); border-bottom: 2px solid var(--ink); }
	form { display: flex; flex-wrap: wrap; gap: 0.8rem; align-items: end; margin-bottom: 1.4rem; }
	form.col { flex-direction: column; align-items: stretch; max-width: 46rem; }
	label { display: flex; flex-direction: column; gap: 0.2rem; font-size: 0.9rem; color: var(--ink-2); }
	label.grow { flex: 1 1 18rem; }
	.hits { list-style: none; padding: 0; margin: 0; }
	.hits li { display: grid; grid-template-columns: var(--margin) 1fr; gap: 1.2rem; padding: 1rem 0; border-bottom: 1px solid var(--rule); }
	.who { display: flex; flex-direction: column; font-size: 0.92rem; }
	blockquote { margin: 0; max-width: 68ch; }
	.links { display: flex; flex-wrap: wrap; gap: 1rem; font-size: 0.9rem; margin: 0.4rem 0 0; }
	.result blockquote { margin: 0.6rem 0; }
	del { color: var(--bad); }
	ins { color: var(--ok); text-decoration: none; border-bottom: 1px solid currentColor; }
	@media (max-width: 640px) { .hits li { grid-template-columns: 1fr; gap: 0.3rem; } .who { flex-direction: row; gap: 0.6rem; } }
</style>
