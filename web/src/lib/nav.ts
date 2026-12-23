// Nav registry. Every item of every stage is registered here up front so
// parallel work never edits this file; an item's badge comes from the status store
// (stores/status.svelte.ts), keyed by the item's id.
import type { Component } from 'svelte';
import LayoutDashboard from '@lucide/svelte/icons/layout-dashboard';
import Globe from '@lucide/svelte/icons/globe';
import HeartPulse from '@lucide/svelte/icons/heart-pulse';
import Server from '@lucide/svelte/icons/server';
import Bug from '@lucide/svelte/icons/bug';
import Database from '@lucide/svelte/icons/database';
import Bell from '@lucide/svelte/icons/bell';
import CalendarClock from '@lucide/svelte/icons/calendar-clock';
import ChartLine from '@lucide/svelte/icons/chart-line';
import MonitorCheck from '@lucide/svelte/icons/monitor-check';
import Siren from '@lucide/svelte/icons/siren';
import Settings from '@lucide/svelte/icons/settings';
import Shield from '@lucide/svelte/icons/shield';
import type { Role } from '#lib/api/types/core.js';

export type NavItem = {
	id: string;
	/** Path inside the workspace ('' = overview) for scope 'workspace'; absolute for 'admin'. */
	href: string;
	icon: Component;
	labelKey: string;
	order: number;
	scope: 'workspace' | 'admin';
	minRole?: Role;
	/** More paths inside the workspace this item stays active on (SSL lives under Sites). */
	also?: string[];
};

export const nav: NavItem[] = [
	{
		id: 'overview',
		href: '',
		icon: LayoutDashboard,
		labelKey: 'nav.overview',
		order: 0,
		scope: 'workspace'
	},
	{
		id: 'sites',
		href: '/sites',
		icon: Globe,
		labelKey: 'nav.sites',
		order: 10,
		scope: 'workspace',
		also: ['/ssl']
	},
	{
		id: 'heartbeats',
		href: '/heartbeats',
		icon: HeartPulse,
		labelKey: 'nav.heartbeats',
		order: 20,
		scope: 'workspace'
	},
	{
		id: 'servers',
		href: '/servers',
		icon: Server,
		labelKey: 'nav.servers',
		order: 30,
		scope: 'workspace'
	},
	{
		id: 'errors',
		href: '/errors',
		icon: Bug,
		labelKey: 'nav.errors',
		order: 40,
		scope: 'workspace'
	},
	{
		id: 'backups',
		href: '/backups',
		icon: Database,
		labelKey: 'nav.backups',
		order: 50,
		scope: 'workspace'
	},
	{
		id: 'maintenance',
		href: '/maintenance',
		icon: CalendarClock,
		labelKey: 'nav.maintenance',
		order: 60,
		scope: 'workspace'
	},
	{
		id: 'status',
		href: '/status-pages',
		icon: MonitorCheck,
		labelKey: 'nav.status',
		order: 62,
		scope: 'workspace'
	},
	{
		id: 'reports',
		href: '/reports',
		icon: ChartLine,
		labelKey: 'nav.reports',
		order: 64,
		scope: 'workspace'
	},
	{
		id: 'incidents',
		href: '/incidents',
		icon: Siren,
		labelKey: 'nav.incidents',
		order: 70,
		scope: 'workspace'
	},
	{
		id: 'notifications',
		href: '/notifications',
		icon: Bell,
		labelKey: 'nav.notifications',
		order: 80,
		scope: 'workspace'
	},
	{
		id: 'settings',
		href: '/settings',
		icon: Settings,
		labelKey: 'nav.settings',
		order: 90,
		scope: 'workspace'
	},
	{
		id: 'admin',
		href: '/admin/workspaces',
		icon: Shield,
		labelKey: 'nav.admin',
		order: 100,
		scope: 'admin'
	}
];
