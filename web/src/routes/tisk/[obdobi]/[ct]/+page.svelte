<script lang="ts">
	import { page } from '$app/state';
	import { get, czDate, stanceText, labelText } from '$lib/api';

	let p = $state<any>(null);
	let error = $state('');
	$effect(() => {
		get<any>(`/v1/prints/${page.params.obdobi}/${page.params.ct}`).then((r) => (p = r)).catch((e) => (error = e.message));
	});
	const vLabels = ['match', 'differ', 'abstained', 'not_voted', 'unclear'];
	const facts = $derived(
		p
			? [
					p.author && `Navrhovatel: ${p.author.replace(/\.$/, '')}.`,
					p.submitted && `Předloženo ${czDate(p.submitted)}.`,
					p.law_number && `Vyhlášeno pod číslem ${p.law_number}`
				]
					.filter(Boolean)
					.join(' ')
			: ''
	);
	const stances = $derived(p?.speeches?.filter((s: any) => s.stance && s.stance !== 'none') ?? []);
</script>

{#if error}<p role="alert">{error}</p>{/if}
{#if p}
	<p class="muted">Sněmovní tisk {p.ct}, volební období {p.obdobi}</p>
	<h1>{p.title}</h1>
	<p>{facts}</p>
	<p class="links"><a href={p.source_url}>tisk na psp.cz</a><a href="/d/print/{p.id_tisk}" data-sveltekit-reload>stránka důkazu</a></p>

	<h2>Projednávání</h2>
	<ol class="timeline">
		{#each p.steps ?? [] as s}<li><span class="num muted">{czDate(s.Date)}</span> {s.Text}</li>{/each}
	</ol>

	{#if p.final_vote}
		<h2>Závěrečné hlasování, {czDate(p.final_vote.date)}</h2>
		<p>Výsledek: <strong>{p.final_vote.result}</strong>. Pro {p.final_vote.for}, proti {p.final_vote.against}, zdrželo se {p.final_vote.abstained}.
			<a href="/d/vote/{p.final_vote.id_hlasovani}" data-sveltekit-reload>jmenovitě</a></p>
		<table>
			<thead><tr><th>Klub</th><th class="r">pro</th><th class="r">proti</th><th class="r">zdržel se</th><th class="r">nehlasoval</th><th class="r">nepřítomen</th></tr></thead>
			<tbody>
				{#each p.final_vote.clubs ?? [] as c}
					<tr><td>{c.Club}</td><td class="r">{c.For}</td><td class="r">{c.Against}</td><td class="r">{c.Abstained}</td><td class="r">{c.NotVoted}</td><td class="r">{c.Absent}</td></tr>
				{/each}
			</tbody>
		</table>
	{:else}
		<p class="muted">Tisk zatím nemá závěrečné hlasování.</p>
	{/if}

	{#if Object.keys(p.class_v_by_club ?? {}).length}
		<h2>Postoj v rozpravě a hlas, podle klubů</h2>
		<p class="muted">Počty poslanců. Rozdíl mezi postojem a hlasem není sám o sobě pochybení: postoj se může změnit pozměňovacími návrhy.</p>
		<table>
			<thead><tr><th>Klub</th>{#each vLabels as l}<th class="r">{labelText[l]}</th>{/each}</tr></thead>
			<tbody>
				{#each Object.entries(p.class_v_by_club) as [club, m]}
					<tr><td>{club}</td>{#each vLabels as l}<td class="r">{(m as any)[l] ?? (l === 'differ' ? '·' : 0)}</td>{/each}</tr>
				{/each}
			</tbody>
		</table>
	{/if}

	<h2>Projevy k tisku</h2>
	{#if (p.speeches ?? []).length === 0}
		<p class="muted">K tisku nejsou zpracované projevy.</p>
	{:else}
		<p class="muted">{p.speeches.length} projevů, z toho {stances.length} s rozpoznaným postojem.</p>
		<table>
			<tbody>
				{#each p.speeches as s}
					<tr><td class="num">{czDate(s.date)}</td><td><a href="/d/speech/{s.speech_id}" data-sveltekit-reload>projev</a></td>
						<td>{s.stance ? stanceText[s.stance] ?? s.stance : ''}</td><td class="steno small">{s.stance_quote}</td></tr>
				{/each}
			</tbody>
		</table>
	{/if}
{/if}

<style>
	.links { display: flex; gap: 1rem; font-size: 0.9rem; }
	.timeline { list-style: none; padding: 0; border-left: 2px solid var(--rule); margin-left: 0.3rem; }
	.timeline li { padding: 0.25rem 0 0.25rem 1rem; position: relative; }
	.timeline li::before { content: ''; position: absolute; left: -6px; top: 0.75rem; width: 10px; height: 10px; border-radius: 50%; background: var(--paper); border: 2px solid var(--bar); }
	.small { font-size: 0.92rem; }
</style>
