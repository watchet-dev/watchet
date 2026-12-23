// The icon of each kind of block.
import type { Component } from 'svelte';
import Bug from '@lucide/svelte/icons/bug';
import Database from '@lucide/svelte/icons/database';
import Globe from '@lucide/svelte/icons/globe';
import HeartPulse from '@lucide/svelte/icons/heart-pulse';
import Server from '@lucide/svelte/icons/server';
import type { BlockKind } from '#lib/api/types/status.js';

export const kindIcon: Record<BlockKind, Component> = {
	site: Globe,
	heartbeat: HeartPulse,
	server: Server,
	backup_job: Database,
	error_project: Bug
};
