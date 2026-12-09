// Client-side pages of a list already in memory. A page past the end (the list shrank after a
// filter or a refresh) clamps to the last page, so a view never goes empty while items exist.

export const PAGE_SIZE = 15;

export type Paginated<T> = {
	items: T[];
	/** Zero-based page actually shown. */
	page: number;
	pages: number;
	/** One-based positions of the first and last shown item; 0 when the list is empty. */
	from: number;
	to: number;
	total: number;
};

export function paginate<T>(all: readonly T[], page: number, size = PAGE_SIZE): Paginated<T> {
	const total = all.length;
	const pages = Math.max(1, Math.ceil(total / size));
	const current = Math.min(Math.max(0, Math.floor(page)), pages - 1);
	const start = current * size;
	const items = all.slice(start, start + size);
	return {
		items,
		page: current,
		pages,
		from: items.length ? start + 1 : 0,
		to: start + items.length,
		total
	};
}
