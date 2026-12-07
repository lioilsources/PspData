<script lang="ts">
	import { get } from '$lib/api';
	let m = $state<any>(null);
	let error = $state('');
	$effect(() => {
		get<any>('/v1/methodology').then((r) => (m = r)).catch((e) => (error = e.message));
	});
	const gate = (name: string) => {
		const g = (m?.uc34?.gates ?? []).find((x: any) => x.name === name);
		return g ? g.value.toLocaleString('cs-CZ') + ' %' : 'zatím neměřeno';
	};
	const pct = (v: number | null | undefined) => (v == null ? 'zatím neměřeno' : (100 * v).toLocaleString('cs-CZ', { maximumFractionDigits: 1 }) + ' %');
</script>

<h1>Metodika</h1>

<h2>Odkud data jsou</h2>
<p>Ze stenozáznamů a otevřených dat Poslanecké sněmovny PČR na psp.cz: projevy, hlasování, tisky a jejich projednávání,
	členství v klubech a funkce. Data stahujeme podle pravidel webu Sněmovny a s uvedením zdroje. Zvukové záznamy
	nestahujeme; odkazujeme na ně.</p>

<h2>Co znamenají štítky</h2>
<dl>
	<dt>odpovídá záznamům</dt><dd>Výrok o dění ve Sněmovně (kdo jak hlasoval, výsledek hlasování, předložení tisku, číslo ve Sbírce, funkce, členství v klubu) souhlasí s jejími záznamy. U štítku je věta ze stránky důkazu a odkaz na originál.</dd>
	<dt>záznamům odporuje</dt><dd>Záznamy Sněmovny výslovně říkají něco jiného.</dd>
	<dt>nelze ověřit</dt><dd>Výrok nejde jednoznačně přiřadit k záznamu, nebo záznam chybí. Nenalezeno vždy znamená „nelze ověřit“, nikdy „nepravda“.</dd>
	<dt>neověřováno</dt><dd>Fakt mimo záznamy Sněmovny (ekonomika, zdravotnictví a podobně). Ten tu neposuzujeme.</dd>
	<dt>postoj a hlas</dt><dd>Porovnání, zda poslanec v rozpravě výslovně podpořil nebo odmítl návrh, s jeho hlasem v závěrečném hlasování. Rozdíl není sám o sobě pochybení: návrh se mezitím mohl změnit pozměňovacími návrhy.</dd>
</dl>

<h2>Jak přesné to je</h2>
{#if error}<p role="alert">{error}</p>{/if}
{#if m}
	<table>
		<tbody>
			<tr><td>Vyhledání doslovného citátu ve stenozáznamech</td><td class="r">{gate('exact_correct_speech_pct')}</td></tr>
			<tr><td>Vyhledání citátu s překlepy a jinými uvozovkami</td><td class="r">{gate('typographic_noise_exact_pct')}</td></tr>
			<tr><td>Vyhledání citátu převyprávěného z poslechu</td><td class="r">{gate('spoken_found_correct_speech_pct')}</td></tr>
			<tr><td>Citát z jiného období správně označen jako nenalezený</td><td class="r">{gate('foreign_period_not_found_pct')}</td></tr>
			<tr><td>Ověřovač záznamů na testovací sadě PSP-QA ({m.uc38?.total?.N ?? 0} výroků)</td><td class="r">{pct(m.uc38?.accuracy)}</td></tr>
			<tr><td>Celý řetěz od volného textu po štítek (PSP-QA, přeformulované výroky)</td><td class="r">{pct(m.uc38_chain?.accuracy)}</td></tr>
			<tr><td>Správnost postoje „pro / proti“ podle ručně ověřeného vzorku ({m.uc36?.gates?.stance_n ?? 0} projevů)</td><td class="r">{pct(m.uc36?.gates?.stance_for_against_precision)}</td></tr>
			<tr><td>Správnost štítku „hlas se od postoje liší“ ({m.uc36?.gates?.differ_n ?? 0} případů)</td><td class="r">{pct(m.uc36?.gates?.differ_precision)}</td></tr>
		</tbody>
	</table>
	{#if !m.gates?.publish_differ}
		<p class="muted">Štítek „hlas se od postoje liší“ zatím nezveřejňujeme: neprošel bránou přesnosti 90 % na ručně ověřeném vzorku.</p>
	{/if}
{/if}

<h2>Co v archivu není</h2>
<p>Neveřejná jednání, části schůzí bez stenozáznamu a výroky mimo Sněmovnu. Stenozáznam je redigovaný přepis, ne doslovný záznam zvuku;
	drobné rozdíly proti zvuku jsou běžné.</p>

<h2>Jak nahlásit chybu</h2>
<p>U každého výroku je odkaz „Nahlásit chybu“. Opravy se projeví při dalším zpracování; předchozí verze štítku zůstává v historii výroku.</p>

<style>
	dt { font-weight: 650; margin-top: 0.8rem; }
	dd { margin: 0.1rem 0 0; max-width: 68ch; }
</style>
