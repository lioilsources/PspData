<script lang="ts">
	import { get, czDate } from '$lib/api';
	let s = $state<any>(null);
	let error = $state('');
	$effect(() => {
		get<any>('/v1/status').then((r) => (s = r)).catch((e) => (error = e.message));
	});
	const gates = $derived((s?.quality?.gates ?? []) as any[]);
</script>

<h1>Stav dat</h1>
{#if error}<p role="alert">{error}</p>{/if}
{#if s}
	<table>
		<tbody>
			<tr><td>Poslední zpracovaný projev</td><td class="num">{czDate(s.last_speech_day)}</td></tr>
			<tr><td>Poslední stenozáznam v indexu Sněmovny</td><td class="num">{czDate(s.last_steno_day)}</td></tr>
			<tr><td>Poslední hlasování</td><td class="num">{czDate(s.last_vote_day)}</td></tr>
			<tr><td>Zpracováno</td><td class="num">{czDate(s.processed)}</td></tr>
			<tr><td>Verze kódu</td><td class="num">{s.commit}</td></tr>
		</tbody>
	</table>

	{#if gates.length}
		<h2>Kontroly kvality posledního zpracování</h2>
		<table>
			<thead><tr><th>Kontrola</th><th class="r">Hodnota</th><th>Výsledek</th></tr></thead>
			<tbody>
				{#each gates as g}
					<tr><td>{g.name}</td><td class="r num">{g.value ?? ''}</td><td>{g.pass ? 'v pořádku' : `neprošlo (cíl ${g.target})`}</td></tr>
				{/each}
			</tbody>
		</table>
	{/if}

	<h2>Poslední běhy</h2>
	<table>
		<thead><tr><th>Běh</th><th>Krok</th><th>Model a prompt</th><th>Začátek</th><th>Konec</th></tr></thead>
		<tbody>
			{#each s.runs ?? [] as r}
				<tr><td class="num">{r.id}</td><td>{r.kind}</td><td class="muted">{r.model} {r.prompt}</td><td class="num">{r.started_at?.slice(0, 16).replace('T', ' ')}</td>
					<td class="num">{r.finished_at ? r.finished_at.slice(0, 16).replace('T', ' ') : 'běží'}</td></tr>
			{/each}
		</tbody>
	</table>
{/if}
