<script lang="ts">
	import { get } from '$lib/api';

	type Row = { week: string; id_klub: number; metric: string; value: number; n: number };
	let rows = $state<Row[]>([]);
	let clubs = $state<{ id_klub: number; zkratka: string; obdobi: string }[]>([]);
	let error = $state('');
	$effect(() => {
		Promise.all([get<{ rows: Row[] }>('/v1/metrics/weekly'), get<{ clubs: typeof clubs }>('/v1/clubs')])
			.then(([w, c]) => {
				rows = w.rows ?? [];
				clubs = c.clubs;
			})
			.catch((e) => (error = e.message));
	});
	const total = (k: number, m: string) => rows.filter((r) => r.id_klub === k && r.metric === m).reduce((a, r) => a + r.value, 0);
	// ratio only with a denominator of at least 20 (plan 1, §12)
	const ratio = (num: number, den: number) => (den >= 20 ? ((100 * num) / den).toLocaleString('cs-CZ', { maximumFractionDigits: 1 }) + ' %' : 'málo dat');
</script>

<h1>Kluby vedle sebe</h1>
<p>Stejné metriky pro všechny kluby, vždy se jmenovatelem. Podíl ukazujeme jen tam, kde je aspoň 20 případů.</p>
{#if error}<p role="alert">{error}</p>{/if}
<div class="scroll">
	<table>
		<thead>
			<tr><th>Klub</th><th class="r">projevů</th><th class="r">výroků</th><th class="r">ověřitelných</th><th class="r">z nich odpovídá</th><th class="r">z nich odporuje</th>
				<th class="r">postoj a hlas, dvojic</th><th class="r">hlas odpovídá postoji</th></tr>
		</thead>
		<tbody>
			{#each clubs as c}
				{@const a = total(c.id_klub, 'class_a')}
				{@const v = ['v_match', 'v_differ', 'v_abstained', 'v_not_voted', 'v_unclear'].reduce((s, m) => s + total(c.id_klub, m), 0)}
				<tr>
					<td><a href="/vyroky?id_klub={c.id_klub}">{c.zkratka}</a> <span class="muted">{c.obdobi}</span></td>
					<td class="r">{total(c.id_klub, 'speeches').toLocaleString('cs-CZ')}</td>
					<td class="r">{total(c.id_klub, 'statements').toLocaleString('cs-CZ')}</td>
					<td class="r">{a}</td>
					<td class="r">{ratio(total(c.id_klub, 'a_supported'), a)}</td>
					<td class="r">{ratio(total(c.id_klub, 'a_refuted'), a)}</td>
					<td class="r">{v}</td>
					<td class="r">{ratio(total(c.id_klub, 'v_match'), v)}</td>
				</tr>
			{/each}
		</tbody>
	</table>
</div>
<p class="muted">Kluby jsou řazené podle čísla v databázi Sněmovny, ne podle výsledků. Pořadí osob nevytváříme.</p>

<style>
	.scroll { overflow-x: auto; }
</style>
