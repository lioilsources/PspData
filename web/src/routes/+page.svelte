<script lang="ts">
	import { get, czDate } from '$lib/api';
	import Bars from '$lib/Bars.svelte';

	type Row = { week: string; id_klub: number; metric: string; value: number; n: number };
	type Change = { id_tisk: number; ct: number; obdobi: string; title: string; date: string; step: string };
	let rows = $state<Row[]>([]);
	let changes = $state<Change[]>([]);
	let status = $state<Record<string, any>>({});
	let error = $state('');

	$effect(() => {
		Promise.all([
			get<{ rows: Row[] }>('/v1/metrics/weekly'),
			get<{ changes: Change[] }>('/v1/prints/changes'),
			get<Record<string, any>>('/v1/status')
		])
			.then(([w, c, s]) => {
				rows = (w.rows ?? []).filter((r) => r.id_klub === 0);
				changes = (c.changes ?? []).slice(0, 12);
				status = s;
			})
			.catch((e) => (error = e.message));
	});

	const series = (metric: string) =>
		rows.filter((r) => r.metric === metric).slice(-52).map((r) => ({ x: r.week, y: r.value, n: r.n }));
	const sum = (metric: string) => rows.filter((r) => r.metric === metric).reduce((a, r) => a + r.value, 0);
</script>

<h1>Co zaznělo ve Sněmovně a co z toho sedí se záznamy</h1>
<p class="lead">
	Projevy poslanců a členů vlády ze stenozáznamů, výroky z nich vybrané a jejich porovnání s tím, jak se hlasovalo
	a co Sněmovna sama zaznamenala. Každé číslo vede na seznam, ze kterého vzniklo.
</p>

{#if error}<p role="alert">{error}</p>{/if}

<dl class="totals num">
	<div><dt>projevů</dt><dd>{sum('speeches').toLocaleString('cs-CZ')}</dd></div>
	<div><dt>výroků</dt><dd><a href="/vyroky">{sum('statements').toLocaleString('cs-CZ')}</a></dd></div>
	<div><dt>ověřitelných ze záznamů</dt><dd><a href="/vyroky?class=A">{sum('class_a').toLocaleString('cs-CZ')}</a></dd></div>
	<div><dt>poslední projev</dt><dd>{czDate(status.last_speech_day)}</dd></div>
</dl>

<h2>Po týdnech, posledních 52 týdnů</h2>
<Bars title="Projevy za týden" points={series('speeches')} />
<Bars title="Výroky za týden" points={series('statements')} />
<Bars title="Výroky ověřitelné ze záznamů Sněmovny" points={series('class_a')} />
<Bars title="Podíl projevů s určeným tiskem" points={series('coverage_print')} />

<h2>Co se změnilo u tisků</h2>
{#if changes.length === 0}
	<p class="muted">Za posledních 14 dní nepřibyl žádný krok projednávání.</p>
{:else}
	<table>
		<tbody>
			{#each changes as c}
				<tr>
					<td class="num">{czDate(c.date)}</td>
					<td><a href="/tisk/{c.obdobi}/{c.ct}">tisk {c.ct}</a></td>
					<td>{c.title}</td>
					<td class="muted">{c.step}</td>
				</tr>
			{/each}
		</tbody>
	</table>
{/if}

<style>
	.lead { font-size: 1.1rem; color: var(--ink-2); }
	.totals { display: flex; flex-wrap: wrap; gap: 1rem 2.6rem; margin: 1.6rem 0 0.4rem; }
	.totals dt { color: var(--ink-2); font-size: 0.9rem; }
	.totals dd { margin: 0; font-size: 1.6rem; font-weight: 650; }
</style>
