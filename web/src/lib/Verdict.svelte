<script lang="ts">
	import { labelText } from './api';
	let { label }: { label: string } = $props();
	const sign: Record<string, string> = { supported: '✓', refuted: '✗', unverifiable: '?', not_checked: '–', match: '=', differ: '≠' };
</script>

<span class="v {label}"><span aria-hidden="true">{sign[label] ?? '·'}</span> {labelText[label] ?? label}</span>

<style>
	.v { display: inline-flex; gap: 0.3em; align-items: baseline; font-size: 0.88rem; font-weight: 600; white-space: nowrap; color: var(--ink-2); }
	.supported, .match { color: var(--ok); }
	.refuted, .differ { color: var(--bad); }
	.unverifiable { color: var(--unk); }
</style>
