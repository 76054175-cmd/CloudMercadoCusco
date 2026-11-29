<script lang="ts">
	import { onMount } from 'svelte';
	import QRCode from 'qrcode';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { ApiError, qhatu } from '#lib/api.js';
	import { auth } from '#lib/auth.svelte.js';
	import {
		DELIVERY_TYPE,
		ORDER_STATUS,
		PAYMENT_METHOD,
		PAYMENT_STATUS,
		SUB_ORDER_STATUS,
		UNIT_TYPES,
		formatPEN
	} from '#lib/constants.js';
	import { pb } from '#lib/pb.js';
	import type { Order, Refund, SubOrder } from '#lib/types.js';

	let order = $state<Order | null>(null);
	let subs = $state<SubOrder[]>([]);
	let refunds = $state<Refund[]>([]);
	let qr = $state('');
	let qrToken = $state('');
	let phase = $state<'loading' | 'ok' | 'notfound'>('loading');
	let busy = $state(false);
	let message = $state('');

	const market = $derived(order?.expand?.market_id);
	const cancellable = $derived(
		!!order &&
			['created', 'preparing_in_stalls'].includes(order.status) &&
			subs.every((s) => s.status === 'pending_vendor')
	);
	const showQR = $derived(!!order && !['created', 'cancelled', 'no_show'].includes(order.status));
	const toCollect = $derived(
		order && order.payment_method === 'pay_at_market' && order.payment_status === 'pending'
			? order.total_amount
			: 0
	);

	async function load() {
		const id = page.params.id!;
		try {
			const [o, s, r] = await Promise.all([
				pb.collection('orders').getOne<Order>(id, { expand: 'market_id' }),
				pb.collection('sub_orders').getFullList<SubOrder>({
					filter: pb.filter('order_id = {:id}', { id }),
					expand: 'stall_id',
					sort: 'created'
				}),
				pb.collection('refunds').getFullList<Refund>({ filter: pb.filter('order_id = {:id}', { id }) })
			]);
			order = o;
			subs = s;
			refunds = r;
			phase = 'ok';
		} catch {
			phase = 'notfound';
		}
	}

	async function loadQR() {
		if (!showQR || qrToken) return;
		try {
			const res = await qhatu<{ token: string }>(`/orders/${order!.id}/qr`, { method: 'GET' });
			qrToken = res.token;
			qr = await QRCode.toDataURL(res.token, { errorCorrectionLevel: 'M', margin: 1, width: 320 });
		} catch (e) {
			message = e instanceof ApiError ? e.message : 'No pudimos generar el QR.';
		}
	}

	$effect(() => {
		if (showQR) loadQR();
	});

	async function cancel() {
		if (!order || !confirm('¿Cancelar este pedido? Se reembolsa el total si ya pagaste.')) return;
		busy = true;
		message = '';
		try {
			const res = await qhatu<{ refunded: boolean; late_cancel: boolean }>(`/orders/${order.id}/cancel`);
			await load(); // primero el estado nuevo (oculta el QR), luego el mensaje
			qr = '';
			qrToken = '';
			message = res.refunded ? 'Pedido cancelado. Reembolsamos el total a tu billetera.' : 'Pedido cancelado.';
		} catch (e) {
			message = e instanceof ApiError ? e.message : 'No pudimos cancelar.';
		} finally {
			busy = false;
		}
	}

	onMount(() => {
		if (!auth.isLoggedIn) {
			phase = 'notfound';
			return;
		}
		load();
		// Tiempo real: el estado cambia cuando los puestos avanzan (Fase 4).
		let unsub: (() => void) | undefined;
		pb.collection('orders')
			.subscribe(page.params.id!, () => load())
			.then((u) => (unsub = u))
			.catch(() => {});
		return () => unsub?.();
	});

	const fmt = (s: string) =>
		new Intl.DateTimeFormat('es-PE', { dateStyle: 'medium', timeStyle: 'short', timeZone: 'America/Lima' }).format(
			new Date(s)
		);
	const REFUND_REASON = {
		item_rejected: 'Producto rechazado por el puesto',
		stall_rejected: 'Puesto rechazó el pedido',
		customer_cancelled: 'Cancelado por ti',
		vendor_timeout: 'El puesto no respondió a tiempo'
	} as const;
</script>

<svelte:head>
	<title>{order ? `Pedido ${order.customer_short_id}` : 'Pedido'} · QhatuDigital</title>
</svelte:head>

<section class="mx-auto max-w-2xl px-4 py-6">
	<a href={resolve('/pedidos')} class="anchor text-sm">← Mis pedidos</a>

	{#if phase === 'loading'}
		<p class="mt-6 opacity-70">Cargando…</p>
	{:else if phase === 'notfound' || !order}
		<p class="mt-6">No encontramos este pedido.</p>
	{:else}
		<article class="mt-3 card overflow-hidden border border-surface-200-800 bg-surface-100-900">
			<header class="space-y-2 bg-primary-500 p-5 text-center text-white">
				<p class="text-sm opacity-90">Comprobante digital · Mercado {market?.name}</p>
				<p class="text-5xl font-bold tracking-wider tabular-nums">{order.customer_short_id}</p>
				<p class="text-xs opacity-90">Tu código de recojo de hoy ({order.business_date})</p>
				<span class="badge {ORDER_STATUS[order.status].tone}">{ORDER_STATUS[order.status].label}</span>
			</header>

			<div class="space-y-5 p-5">
				{#if order.status === 'created'}
					<div class="card preset-tonal-warning p-3 text-sm">
						Falta completar el pago.
						<a class="anchor" href={resolve('/pagar/[grupo]', { grupo: order.checkout_group_id })}>Ir a pagar</a>
					</div>
				{/if}

				{#if showQR}
					<div class="text-center">
						{#if qr}
							<img src={qr} alt="Código QR de recojo del pedido {order.customer_short_id}" class="mx-auto size-64 rounded-base bg-white p-2" />
							<p class="mt-2 text-sm opacity-80">
								{#if order.delivery_type === 'pickup_main_gate'}
									Muéstralo en la puerta principal: {market?.hub_location_desc}.
								{:else}
									El repartidor lo muestra en la puerta para recoger tu pedido.
								{/if}
							</p>
						{:else}
							<div class="mx-auto size-64 animate-pulse rounded-base bg-surface-200-800"></div>
						{/if}
					</div>
				{/if}

				{#if toCollect > 0}
					<p class="card preset-tonal-primary p-3 text-center">
						Pagarás <strong class="text-lg">{formatPEN(toCollect)}</strong> en efectivo al recoger.
					</p>
				{/if}

				<dl class="grid grid-cols-2 gap-2 text-sm">
					<dt class="opacity-70">Entrega</dt>
					<dd>{DELIVERY_TYPE[order.delivery_type].icon} {DELIVERY_TYPE[order.delivery_type].label}</dd>
					{#if order.delivery_type !== 'pickup_main_gate'}
						<dt class="opacity-70">Dirección</dt>
						<dd>{order.delivery_address} <span class="opacity-70">({order.delivery_reference})</span></dd>
					{/if}
					<dt class="opacity-70">Pago</dt>
					<dd>{PAYMENT_METHOD[order.payment_method]} · {PAYMENT_STATUS[order.payment_status]}</dd>
					<dt class="opacity-70">Celular</dt>
					<dd>{order.contact_phone}</dd>
					<dt class="opacity-70">Fecha</dt>
					<dd>{fmt(order.created)}</dd>
				</dl>

				{#each subs as s (s.id)}
					<section class="border-t border-surface-200-800 pt-3">
						<div class="flex flex-wrap items-baseline justify-between gap-2">
							<h2 class="font-semibold">{s.expand?.stall_id?.name}</h2>
							<span class="text-xs opacity-70">{SUB_ORDER_STATUS[s.status]}</span>
						</div>
						<ul class="mt-1 space-y-1 text-sm">
							{#each s.items as l (l.product_id)}
								<li class="flex justify-between gap-2 {l.status === 'rejected' ? 'line-through opacity-60' : ''}">
									<span>{l.qty} × {l.name} <span class="opacity-60">({UNIT_TYPES[l.unit_type]})</span></span>
									<span class="tabular-nums">{formatPEN(l.line_total)}</span>
								</li>
							{/each}
						</ul>
					</section>
				{/each}

				<dl class="space-y-1 border-t border-surface-200-800 pt-3 text-sm">
					<div class="flex justify-between"><dt>Productos</dt><dd>{formatPEN(order.items_subtotal)}</dd></div>
					<div class="flex justify-between"><dt>Envío</dt><dd>{formatPEN(order.delivery_fee)}</dd></div>
					{#if order.refund_amount > 0}
						<div class="flex justify-between text-success-700-300"><dt>Reembolsado</dt><dd>−{formatPEN(order.refund_amount)}</dd></div>
					{/if}
					<div class="flex justify-between text-base font-bold"><dt>Total</dt><dd>{formatPEN(order.total_amount)}</dd></div>
				</dl>

				{#if refunds.length > 0}
					<ul class="space-y-1 text-xs opacity-80">
						{#each refunds as r (r.id)}
							<li>
								{REFUND_REASON[r.reason]} · {formatPEN(r.amount)} ·
								{r.status === 'processed' ? 'reembolsado' : r.status === 'not_applicable' ? 'no se cobra' : 'en proceso'}
							</li>
						{/each}
					</ul>
				{/if}

				{#if message}
					<p class="card preset-tonal p-3 text-sm" role="status">{message}</p>
				{/if}

				{#if cancellable && order.status !== 'created'}
					<button type="button" class="btn w-full preset-tonal-error" disabled={busy} onclick={cancel}>
						Cancelar pedido
					</button>
					<p class="text-center text-xs opacity-70">
						Puedes cancelar mientras ningún puesto haya empezado a preparar.
					</p>
				{/if}
			</div>
		</article>
	{/if}
</section>
