<script lang="ts">
	import { onMount } from 'svelte';
	import { resolve } from '$app/paths';
	import { auth } from '#lib/auth.svelte.js';
	import LoginDialog from '#lib/components/LoginDialog.svelte';
	import { ORDER_STATUS, PAYMENT_METHOD, formatPEN } from '#lib/constants.js';
	import { pb } from '#lib/pb.js';
	import type { Order } from '#lib/types.js';

	let orders = $state<Order[]>([]);
	let loading = $state(true);
	let loginOpen = $state(false);

	const active = $derived(orders.filter((o) => !['completed', 'cancelled', 'no_show'].includes(o.status)));
	const past = $derived(orders.filter((o) => ['completed', 'cancelled', 'no_show'].includes(o.status)));

	async function load() {
		if (!auth.isLoggedIn) {
			loading = false;
			return;
		}
		loading = true;
		try {
			orders = await pb.collection('orders').getFullList<Order>({
				filter: pb.filter('customer_id = {:u}', { u: auth.record!.id }),
				expand: 'market_id',
				sort: '-created'
			});
		} finally {
			loading = false;
		}
	}

	onMount(load);

	const fmtDate = (s: string) =>
		new Intl.DateTimeFormat('es-PE', { dateStyle: 'medium', timeStyle: 'short', timeZone: 'America/Lima' }).format(
			new Date(s)
		);
</script>

<svelte:head>
	<title>Mis pedidos · QhatuDigital</title>
</svelte:head>

{#snippet list(items: Order[])}
	<ul class="mt-3 space-y-3">
		{#each items as o (o.id)}
			<li>
				<a
					href={resolve('/pedidos/[id]', { id: o.id })}
					class="card flex flex-wrap items-center gap-3 border border-surface-200-800 bg-surface-100-900 p-4 hover:border-primary-500"
				>
					<span class="rounded-base bg-primary-500 px-3 py-2 text-lg font-bold text-white tabular-nums">
						{o.customer_short_id}
					</span>
					<span class="min-w-0 flex-1">
						<span class="block font-semibold">Mercado {o.expand?.market_id?.name}</span>
						<span class="block text-xs opacity-70">{fmtDate(o.created)} · {PAYMENT_METHOD[o.payment_method]}</span>
					</span>
					<span class="text-right">
						<span class="block font-semibold">{formatPEN(o.total_amount)}</span>
						<span class="badge text-xs {ORDER_STATUS[o.status].tone}">{ORDER_STATUS[o.status].label}</span>
					</span>
				</a>
			</li>
		{/each}
	</ul>
{/snippet}

<section class="mx-auto max-w-3xl px-4 py-6">
	<h1 class="h2">Mis pedidos</h1>

	{#if !auth.isLoggedIn}
		<div class="mt-6 card preset-tonal p-6 text-center">
			<p>Inicia sesión para ver tus pedidos.</p>
			<button type="button" class="btn mt-3 preset-filled-primary-500" onclick={() => (loginOpen = true)}>
				Iniciar sesión
			</button>
		</div>
	{:else if loading}
		<p class="mt-6 opacity-70">Cargando…</p>
	{:else if orders.length === 0}
		<div class="mt-10 text-center">
			<p class="opacity-80">Todavía no tienes pedidos.</p>
			<a href={resolve('/')} class="btn mt-4 preset-filled-primary-500">Elegir un mercado</a>
		</div>
	{:else}
		{#if active.length > 0}
			<h2 class="mt-6 h4">En curso</h2>
			{@render list(active)}
		{/if}
		{#if past.length > 0}
			<h2 class="mt-8 h4">Anteriores</h2>
			{@render list(past)}
		{/if}
	{/if}
</section>

<LoginDialog
	open={loginOpen}
	onclose={() => (loginOpen = false)}
	onsuccess={() => {
		loginOpen = false;
		load();
	}}
/>
