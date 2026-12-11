// Thin client for the read-only API served by psp serve.
export async function get<T>(path: string, fetchFn: typeof fetch = fetch): Promise<T> {
	const r = await fetchFn(path);
	if (!r.ok) throw new Error(await errorText(r));
	return r.json();
}

export async function post<T>(path: string, body: unknown, fetchFn: typeof fetch = fetch): Promise<T> {
	const r = await fetchFn(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
	if (!r.ok) throw new Error(await errorText(r));
	return r.json();
}

async function errorText(r: Response): Promise<string> {
	try {
		const j = await r.json();
		return messages[j.error] ?? `Služba odpověděla chybou ${r.status}.`;
	} catch {
		return `Služba odpověděla chybou ${r.status}.`;
	}
}

const messages: Record<string, string> = {
	rate_limited: 'Příliš mnoho dotazů za sekundu. Zkuste to za chvíli znovu.',
	missing_q: 'Napište, co hledáte.',
	missing_quote: 'Vložte citát, který chcete ověřit.',
	llm_unavailable: 'Ověření volného textu teď neběží. Zkuste vyhledat výrok v seznamu.',
	not_found: 'Záznam neexistuje.'
};

export function czDate(iso: string | undefined | null): string {
	if (!iso) return '';
	const [y, m, d] = iso.slice(0, 10).split('-').map(Number);
	if (!y) return iso;
	return `${d}. ${m}. ${y}`;
}

export const labelText: Record<string, string> = {
	supported: 'odpovídá záznamům',
	refuted: 'záznamům odporuje',
	unverifiable: 'nelze ověřit',
	not_checked: 'neověřováno',
	match: 'hlas odpovídá postoji',
	differ: 'hlas se od postoje liší',
	abstained: 'zdržel se',
	not_voted: 'nehlasoval',
	unclear: 'postoj nejasný',
	no_final_vote: 'bez závěrečného hlasování'
};

export const stanceText: Record<string, string> = {
	for: 'pro', against: 'proti', conditional: 'podmíněně', neutral: 'věcně', unclear: 'nejasně', none: 'netýká se'
};

export const kindText: Record<string, string> = {
	fact: 'fakt', opinion: 'názor', prediction: 'předpověď', procedural: 'procedura'
};

export const reasonText: Record<string, string> = {
	external: 'týká se věcí mimo záznamy Sněmovny',
	ambiguous_person: 'jméno odpovídá více poslancům nebo žádnému',
	ambiguous_reference: 'není jasné, o který tisk jde',
	ambiguous_time: 'není jasné, o které období jde',
	no_final_vote: 'tisk nemá závěrečné hlasování',
	not_final_vote: 'nejde o závěrečné hlasování',
	mixed_vote: 'klub hlasoval nejednotně',
	unsupported_subject: 'tento typ podmětu neumíme ověřit',
	unsupported_predicate: 'tento typ výroku neumíme ověřit',
	unsupported_value: 'tvrzenou hodnotu neumíme porovnat',
	no_record: 'v záznamech není údaj, který by výrok potvrdil nebo vyvrátil',
	did_not_vote: 'osoba v hlasování nehlasovala',
	not_mp_in_vote: 'osoba nebyla v hlasování poslancem',
	unknown_speaker: 'řečníka se nepodařilo určit',
	status_unknown: 'stav projednávání k datu nejde určit'
};

// local turns a public evidence URL into a path on this site.
export function local(url: string): string {
	try {
		const u = new URL(url);
		return u.pathname;
	} catch {
		return url;
	}
}
