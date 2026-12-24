import { ContextMenu as ContextMenuPrimitive } from 'bits-ui';
// The items of both menus are one bits-ui component, so their styles are shared.
import { Item, Separator } from '../dropdown-menu/index.js';
import Content from './context-menu-content.svelte';

const Root = ContextMenuPrimitive.Root;
const Trigger = ContextMenuPrimitive.Trigger;

export { Content, Item, Root, Separator, Trigger };
