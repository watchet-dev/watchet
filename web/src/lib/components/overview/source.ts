// Icon of an incident's source type.
import type { Component } from 'svelte';
import Activity from '@lucide/svelte/icons/activity';
import Bug from '@lucide/svelte/icons/bug';
import Database from '@lucide/svelte/icons/database';
import Globe from '@lucide/svelte/icons/globe';
import Lock from '@lucide/svelte/icons/lock';
import Server from '@lucide/svelte/icons/server';
import Shield from '@lucide/svelte/icons/shield';

const icons: Record<string, Component> = {
	site: Globe,
	ssl: Lock,
	server: Server,
	error_project: Bug,
	backup_job: Database,
	backup_repo: Database,
	workspace: Shield
};

export const sourceIcon = (type: string): Component => icons[type] ?? Activity;
