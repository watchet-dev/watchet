import { expect, it } from 'vitest';
import { configForm, configPatch, DEFAULT_CONFIG } from './config.js';

const server = {
	docker_enabled: false,
	docker_alert_removed: false,
	docker_history: false,
	sample_interval_s: 10,
	send_interval_s: 30,
	disk_interval_s: 60,
	mounts_exclude: ['/boot', '/boot/*', '/snap/*'],
	nic_exclude: ['lo', 'veth*', 'docker*', 'br-*']
};

it('matches the defaults of a new server', () => {
	expect(configForm(server)).toEqual(DEFAULT_CONFIG);
	expect(configPatch(configForm(server), DEFAULT_CONFIG)).toEqual({});
});

it('patches only the changed fields with the lists parsed', () => {
	const next = {
		...DEFAULT_CONFIG,
		docker_enabled: true,
		docker_alert_removed: true,
		docker_history: true,
		send_interval_s: 60,
		nic_exclude: 'lo, tun*,,lo '
	};
	expect(configPatch(DEFAULT_CONFIG, next)).toEqual({
		docker_enabled: true,
		docker_alert_removed: true,
		docker_history: true,
		send_interval_s: 60,
		nic_exclude: ['lo', 'tun*']
	});
});

it('sends an emptied filter as an empty list', () => {
	expect(configPatch(DEFAULT_CONFIG, { ...DEFAULT_CONFIG, mounts_exclude: ' ' })).toEqual({
		mounts_exclude: []
	});
});
