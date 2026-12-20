// JSON whose integers may pass 2^53, such as the free-form data of an error event (S4-NRM-1): the hub keeps their
// digits, and a plain JSON.parse would round them. JSON.parse source text access (Chrome 114, Firefox 135,
// Safari 18.4) gives the reviver each number's text; JSON.rawJSON keeps it, and JSON.stringify writes it back as
// a number. Browsers without it round as before. TypeScript's lib does not declare these yet.

type RawJSON = (text: string) => unknown;
type SourceContext = { source?: string };

const rawJSON = (JSON as unknown as { rawJSON?: RawJSON }).rawJSON;
const integer = /^-?\d+$/;

function keepDigits(_key: string, value: unknown, context?: SourceContext): unknown {
	const source = context?.source;
	if (
		rawJSON &&
		typeof value === 'number' &&
		!Number.isSafeInteger(value) &&
		source &&
		integer.test(source)
	) {
		return rawJSON(source);
	}
	return value;
}

/** JSON.parse that keeps the digits of integers past 2^53; other values parse as usual. */
export function parseExact(text: string): unknown {
	return rawJSON ? JSON.parse(text, keepDigits) : JSON.parse(text);
}
