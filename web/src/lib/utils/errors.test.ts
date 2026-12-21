import { describe, expect, it } from 'vitest';
import { ApiError } from '#lib/api/http.js';
import { fieldErrors } from './errors.js';

describe('fieldErrors', () => {
	it('S17-UI-2 reads a group_id error from the groups texts in every form', () => {
		const e = new ApiError(400, 'validation', 'invalid input', {
			group_id: { code: 'not_found', message: 'group not found' },
			name: { code: 'required', message: 'name is required' }
		});
		expect(fieldErrors(e, 'sites')).toEqual({
			group_id: 'This group no longer exists',
			name: 'Required.'
		});
	});
});
