<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { ApiError, qhatu } from '#lib/api.js';
	import { auth } from '#lib/auth.svelte.js';
	import { cart } from '#lib/cart.svelte.js';
	import { formatPEN } from '#lib/constants.js';
	import { pb } from '#lib/pb.js';
	import type { Order } from '#lib/types.js';

	let orders = $state<Order[]>([]);
	let phase = $state<'loading' | 'pending' | 'busy' | 'approved' | 'rejected' | 'error'>('loading');
	let error = $state('');

	const total = $derived(orders.reduce((s, o) => s + o.total_amount, 0));

	async function load() {
		try {
			orders = await pb.collection('orders').getFullList<Order>({
				filter: pb.filter('checkout_group_id = {:g}', { g: page.params.grupo }),
				expand: 'market_id',
				sort: 'created'
			});
			if (orders.length === 0) throw new Error('not found');
			const st = orders[0].status;
			phase = st === 'created' ? 'pending' : st === 'cancelled' ? 'rejected' : 'approved';
		} catch {
			phase = 'error';
			error = 'No encontramos este pago.';
		}
	}

	async function decide(approve: boolean) {
		phase = 'busy';
		error = '';
		try {
			await qhatu(`/payments/${page.params.grupo}/simulate`, { body: { approve } });
			await load();
			// El carrito se vacía solo si el pago se aprobó.
			if (orders[0]?.status === 'preparing_in_stalls') {
				for (const o of orders) cart.clearMarket(o.market_id);
			}
		} catch (e) {
			error = e instanceof ApiError ? e.message : 'La pasarela no responde.';
			await load();
		}
	}

	onMount(() => {
		if (!auth.isLoggedIn) return goto(resolve('/checkout'));
		load();
	});
</script>

<svelte:head>
	<title>Pago · QhatuDigital</title>
</svelte:head>

<section class="mx-auto max-w-md px-4 py-8">
	{#if phase === 'loading'}
		<p class="text-center opacity-70">Cargando…</p>
	{:else if phase === 'error'}
		<p class="text-center">{error}</p>
		<p class="mt-4 text-center"><a class="anchor" href={resolve('/pedidos')}>Ver mis pedidos</a></p>
	{:else}
		<div class="card overflow-hidden border border-surface-200-800 bg-surface-100-900 shadow-xl">
			<header class="bg-[#742284] p-5 text-center text-white">
				<p class="text-sm opacity-80">Simulador de pago</p>
				<p class="text-2xl font-bold">Yape / Plin</p>
			</header>
			<div class="space-y-4 p-5">
				<div class="text-center">
					<p class="text-sm opacity-70">Pagar a</p>
					<p class="font-semibold">
						{orders.map((o) => `Mercado ${o.expand?.market_id?.name ?? ''}`).join(' + ')}
					</p>
					<p class="mt-2 text-4xl font-bold tabular-nums">{formatPEN(total)}</p>
				</div>

				<ul class="space-y-1 text-sm">
					{#each orders as o (o.id)}
						<li class="flex justify-between">
							<span>{o.expand?.market_id?.name} · <strong>{o.customer_short_id}</strong></span>
							<span>{formatPEN(o.total_amount)}</span>
						</li>
					{/each}
				</ul>

				{#if phase === 'pending' || phase === 'busy'}
					<p class="card preset-tonal-warning p-2 text-xs">
						Versión de prueba: no se cobra dinero real. Elige el resultado del pago.
					</p>
					<div class="grid grid-cols-2 gap-3">
						<button type="button" class="btn preset-tonal-error" disabled={phase === 'busy'} onclick={() => decide(false)}>
							Rechazar
						</button>
						<button type="button" class="btn preset-filled-success-500" disabled={phase === 'busy'} onclick={() => decide(true)}>
							Aprobar
						</button>
					</div>
				{:else if phase === 'approved'}
					<div class="text-center" role="status">
						<p class="text-3xl" aria-hidden="true">✅</p>
						<p class="font-semibold">¡Pago aprobado!</p>
						<p class="text-sm opacity-80">Los puestos ya están preparando tu pedido.</p>
						<a
							class="btn mt-4 w-full preset-filled-primary-500"
							href={orders.length === 1 ? resolve('/pedidos/[id]', { id: orders[0].id }) : resolve('/pedidos')}
						>
							Ver mi comprobante
						</a>
					</div>
				{:else}
					<div class="text-center" role="alert">
						<p class="text-3xl" aria-hidden="true">❌</p>
						<p class="font-semibold">Pago rechazado</p>
						<p class="text-sm opacity-80">No se cobró nada. Tus productos siguen en el carrito.</p>
						<a class="btn mt-4 w-full preset-filled-primary-500" href={resolve('/checkout')}>Intentar de nuevo</a>
					</div>
				{/if}
				{#if error}
					<p class="text-sm text-error-600-400" role="alert">{error}</p>
				{/if}
			</div>
		</div>
	{/if}
</section>
