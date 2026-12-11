<script lang="ts">
	// Single-series weekly bars with a per-bar hover tooltip and a table view.
	let { title, points, unit = '' }: { title: string; points: { x: string; y: number; n?: number }[]; unit?: string } = $props();
	const W = 640, H = 140, pad = 24;
	let hover = $state(-1);
	let showTable = $state(false);
	const max = $derived(Math.max(1, ...points.map((p) => p.y)));
	const bw = $derived(points.length ? (W - pad) / points.length : 0);
	const fmt = (v: number) => (Number.isInteger(v) ? v.toLocaleString('cs-CZ') : v.toLocaleString('cs-CZ', { maximumFractionDigits: 2 }));
</script>

<figure>
	<figcaption>
		<span class="t">{title}</span>
		<button class="quiet" onclick={() => (showTable = !showTable)}>{showTable ? 'Zobrazit graf' : 'Zobrazit tabulku'}</button>
	</figcaption>
	{#if points.length === 0}
		<p class="muted">Pro toto období zatím nejsou data.</p>
	{:else if showTable}
		<table>
			<thead><tr><th>Týden</th><th class="r">Hodnota</th></tr></thead>
			<tbody>
				{#each points as p}<tr><td>{p.x}</td><td class="r">{fmt(p.y)}{unit}</td></tr>{/each}
			</tbody>
		</table>
	{:else}
		<div class="wrap">
			<svg viewBox="0 0 {W} {H + 18}" role="img" aria-label={title}>
				<line x1={pad} x2={W} y1={H} y2={H} class="axis" />
				<text x={pad - 4} y={10} class="tick" text-anchor="end">{fmt(max)}</text>
				<text x={pad - 4} y={H} class="tick" text-anchor="end">0</text>
				{#each points as p, i}
					{@const h = (p.y / max) * (H - 8)}
					<rect x={pad + i * bw + 1} y={H - h} width={Math.max(1, bw - 2)} height={h} rx={Math.min(4, bw / 3)} class="bar" class:on={hover === i} />
					<rect x={pad + i * bw} y={0} width={bw} height={H} fill="transparent" role="presentation"
						onmouseenter={() => (hover = i)} onmouseleave={() => (hover = -1)} />
				{/each}
				<text x={pad} y={H + 15} class="tick">{points[0].x}</text>
				<text x={W} y={H + 15} class="tick" text-anchor="end">{points[points.length - 1].x}</text>
			</svg>
			{#if hover >= 0}
				<div class="tip" style="left: {Math.min(80, ((pad + hover * bw) / W) * 100)}%">
					<strong>{points[hover].x}</strong><br />{fmt(points[hover].y)}{unit}{#if points[hover].n !== undefined && points[hover].n !== points[hover].y}<span class="muted"> z {points[hover].n}</span>{/if}
				</div>
			{/if}
		</div>
	{/if}
</figure>

<style>
	figure { margin: 1rem 0 1.8rem; max-width: 46rem; }
	figcaption { display: flex; justify-content: space-between; align-items: baseline; }
	.t { font-weight: 600; }
	.wrap { position: relative; }
	svg { width: 100%; height: auto; display: block; }
	.bar { fill: var(--bar); }
	.bar.on { fill: var(--link); }
	.axis { stroke: var(--rule); stroke-width: 1; }
	.tick { fill: var(--ink-2); font-size: 11px; }
	.tip { position: absolute; top: 0; background: var(--sheet); border: 1px solid var(--rule); border-radius: 4px; padding: 0.3rem 0.5rem; font-size: 0.85rem; pointer-events: none; }
</style>
