import { describe, expect, it } from 'vitest';
import { collapseKey, loadCollapsed, saveCollapsed } from './storage.js';

const memory = () => {
	const m = new Map<string, string>();
	return {
		getItem: (k: string) => m.get(k) ?? null,
		setItem: (k: string, v: string) => void m.set(k, v)
	};
};

describe('collapsed sections', () => {
	it('S17-UI-1 remembers the collapsed sections per workspace and list', () => {
		const s = memory();
		saveCollapsed(s, 'acme', 'sites', new Set(['a', 'none']));
		expect([...loadCollapsed(s, 'acme', 'sites')].sort()).toEqual(['a', 'none']);
		expect(loadCollapsed(s, 'acme', 'ssl').size).toBe(0);
		expect(loadCollapsed(s, 'other', 'sites').size).toBe(0);
		expect(collapseKey('acme', 'sites')).not.toBe(collapseKey('acme', 'ssl'));
	});

	it('S17-UI-1 ignores a broken stored value and a storage that throws', () => {
		const s = memory();
		s.setItem(collapseKey('acme', 'sites'), '{oops');
		expect(loadCollapsed(s, 'acme', 'sites').size).toBe(0);
		const bad = {
			getItem: () => {
				throw new Error('denied');
			},
			setItem: () => {
				throw new Error('denied');
			}
		};
		expect(loadCollapsed(bad, 'acme', 'sites').size).toBe(0);
		expect(() => saveCollapsed(bad, 'acme', 'sites', new Set(['a']))).not.toThrow();
	});
});
