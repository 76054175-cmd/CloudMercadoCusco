<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { ApiError, qhatu } from '#lib/api.js';
	import { auth } from '#lib/auth.svelte.js';
	import { normalizePhone } from '#lib/phone.js';
	import { settingNumber } from '#lib/settings.js';
	import { cart, isAvailable } from '#lib/cart.svelte.js';
	import LoginDialog from '#lib/components/LoginDialog.svelte';
	import OtpDialog from '#lib/components/OtpDialog.svelte';
	import {
		DELIVERY_TYPE,
		PAYMENT_METHOD,
		UNIT_TYPES,
		formatPEN,
		type DeliveryType,
		type PaymentMethod
	} from '#lib/constants.js';

	// ---- respuesta de /checkout/preview (ver backend/core/qhatu/quote.go)
	interface Issue {
		code: string;
		message: string;
		product_id?: string;
	}
	interface QuoteOrder {
		market_id: string;
		market_name: string;
		delivery_type: DeliveryType;
		delivery_options: { type: DeliveryType; available: boolean; fee: number; estimated?: boolean }[];
		delivery_eta_min?: number;
		lines: {
			product_id: string;
			name: string;
			unit_type: keyof typeof UNIT_TYPES;
			qty: number;
			unit_price: number;
			line_total: number;
			stall_name: string;
		}[];
		items_subtotal: number;
		delivery_fee: number;
		total: number;
		issues: Issue[];
	}
	interface Quote {
		ok: boolean;
		orders: QuoteOrder[];
		total: number;
		issues: Issue[];
		pay_at_market: { allowed: boolean; needs_otp: boolean; reasons: Issue[] };
		hours_ignored?: boolean;
		sms_verified: boolean;
	}

	interface MarketForm {
		include: boolean;
		delivery: DeliveryType;
		address: string;
		reference: string;
	}

	let forms = $state<Record<string, MarketForm>>({});
	let phone = $state('');
	let payment = $state<PaymentMethod>('digital_wallet');
	let quote = $state<Quote | null>(null);
	let loading = $state(false);
	let submitting = $state(false);
	let error = $state('');
	let loginOpen = $state(false);
	let otpOpen = $state(false);
	let minOrder = $state<number | null>(null);

	const markets = $derived(
		cart.byMarket
			.map((m) => ({ ...m, items: m.stalls.flatMap((s) => s.items).filter(isAvailable) }))
			.filter((m) => m.items.length > 0)
	);

	// Un formulario por mercado del carrito. Los que no llegan al mínimo empiezan desmarcados.
	$effect(() => {
		if (minOrder === null) return;
		for (const m of markets) {
			forms[m.marketId] ??= {
				include: m.subtotal >= minOrder,
				delivery: 'pickup_main_gate',
				address: '',
				reference: ''
			};
		}
	});

	$effect(() => {
		if (auth.record?.phone && !phone) phone = normalizePhone(auth.record.phone) || auth.record.phone;
	});

	const included = $derived(markets.filter((m) => forms[m.marketId]?.include));
	const allPickup = $derived(included.every((m) => forms[m.marketId]?.delivery === 'pickup_main_gate'));

	function payload() {
		return {
			orders: included.map((m) => {
				const f = forms[m.marketId];
				return {
					market_id: m.marketId,
					delivery_type: f.delivery,
					delivery_address: f.address,
					delivery_reference: f.reference,
					items: m.items.map((i) => ({ product_id: i.productId, qty: i.qty }))
				};
			})
		};
	}

	// Vista previa con espera corta para no llamar en cada tecla.
	let seq = 0;
	let debounce: ReturnType<typeof setTimeout> | undefined;
	$effect(() => {
		const body = JSON.stringify(payload());
		if (!auth.isCustomer || included.length === 0) {
			quote = null;
			return;
		}
		clearTimeout(debounce);
		debounce = setTimeout(() => refresh(body), 350);
		return () => clearTimeout(debounce);
	});

	async function refresh(body = JSON.stringify(payload())) {
		const my = ++seq;
		loading = true;
		try {
			const q = await qhatu<Quote>('/checkout/preview', { body: JSON.parse(body) });
			if (my !== seq) return;
			quote = q;
			error = '';
			syncCartPrices(q);
		} catch (e) {
			if (my === seq) error = e instanceof ApiError ? e.message : 'No pudimos calcular tu pedido.';
		} finally {
			if (my === seq) loading = false;
		}
	}

	/** Si el servidor tiene otro precio, el carrito se actualiza (el servidor manda). */
	function syncCartPrices(q: Quote) {
		for (const o of q.orders) {
			for (const l of o.lines) {
				const item = cart.items.find((i) => i.productId === l.product_id);
				if (item && item.price !== l.unit_price) cart.patch(l.product_id, { price: l.unit_price });
			}
		}
	}

	const quoteFor = (marketId: string) => quote?.orders.find((o) => o.market_id === marketId);
	const pam = $derived(quote?.pay_at_market);

	$effect(() => {
		if (payment === 'pay_at_market' && pam && !pam.allowed) payment = 'digital_wallet';
	});

	const phoneOk = $derived(normalizePhone(phone) !== '');
	const canSubmit = $derived(
		!!quote?.ok && !loading && !submitting && phoneOk && included.length > 0
	);

	async function submit() {
		if (payment === 'pay_at_market' && pam?.needs_otp) {
			otpOpen = true;
			return;
		}
		submitting = true;
		error = '';
		try {
			const res = await qhatu<{
				checkout_group_id: string;
				orders: { id: string; market_id: string }[];
			}>('/checkout', { body: { ...payload(), payment_method: payment, contact_phone: normalizePhone(phone) } });

			if (payment === 'pay_at_market') {
				for (const o of res.orders) cart.clearMarket(o.market_id);
				await goto(
					res.orders.length === 1
						? resolve('/pedidos/[id]', { id: res.orders[0].id })
						: resolve('/pedidos')
				);
			} else {
				// El carrito se vacía recién cuando el pago se aprueba.
				await goto(resolve('/pagar/[grupo]', { grupo: res.checkout_group_id }));
			}
		} catch (e) {
			if (e instanceof ApiError) {
				if (e.code === 'otp_required') otpOpen = true;
				else error = e.message;
				const q = e.data.quote as Quote | undefined;
				if (q) quote = q;
			} else {
				error = 'No pudimos registrar tu pedido. Revisa tu conexión.';
			}
		} finally {
			submitting = false;
		}
	}

	onMount(() => {
		settingNumber('min_order_amount', 10).then((v) => (minOrder = v));
		auth.refresh();
		if (!auth.isLoggedIn) loginOpen = true;
	});
</script>

<svelte:head>
	<title>Pagar · QhatuDigital</title>
</svelte:head>

<section class="mx-auto max-w-4xl px-4 py-6">
	<a href={resolve('/carrito')} class="anchor text-sm">← Volver al carrito</a>
	<h1 class="mt-2 h2">Confirmar pedido</h1>

	{#if markets.length === 0}
		<div class="mt-10 text-center">
			<p class="opacity-80">No hay productos disponibles en tu carrito.</p>
			<a href={resolve('/')} class="btn mt-4 preset-filled-primary-500">Elegir un mercado</a>
		</div>
	{:else if !auth.isLoggedIn}
		<div class="mt-6 card preset-tonal p-6 text-center">
			<p>Inicia sesión para terminar tu compra. Tu carrito no se pierde.</p>
			<button type="button" class="btn mt-3 preset-filled-primary-500" onclick={() => (loginOpen = true)}>
				Iniciar sesión
			</button>
		</div>
	{:else if !auth.isCustomer}
		<div class="mt-6 card preset-tonal-warning p-4">
			Estás con una cuenta de <strong>{auth.record?.role}</strong>. Para comprar usa una cuenta de cliente.
			<button type="button" class="anchor ml-1" onclick={() => auth.logout()}>Cerrar sesión</button>
		</div>
	{:else}
		{#if quote?.hours_ignored}
			<p class="mt-3 card preset-tonal-warning p-2 text-xs">
				Modo desarrollo: se ignora el horario de atención de los mercados.
			</p>
		{/if}
		{#each quote?.issues ?? [] as i (i.code)}
			<p class="mt-3 card preset-tonal-error p-3 text-sm" role="alert">{i.message}</p>
		{/each}

		<form class="mt-4 space-y-6" onsubmit={(e) => (e.preventDefault(), submit())}>
			{#each markets as m (m.marketId)}
				{@const f = forms[m.marketId]}
				{@const q = quoteFor(m.marketId)}
				{#if f}
					<fieldset class="card border border-surface-200-800 bg-surface-100-900 p-4 {f.include ? '' : 'opacity-60'}">
						<legend class="sr-only">Mercado {m.marketName}</legend>
						<div class="flex flex-wrap items-center justify-between gap-2">
							<h2 class="h4">Mercado {m.marketName}</h2>
							{#if markets.length > 1}
								<label class="flex items-center gap-2 text-sm">
									<input class="checkbox" type="checkbox" bind:checked={f.include} />
									Incluir en este pago
								</label>
							{/if}
						</div>

						{#if f.include}
							<ul class="mt-3 space-y-1 text-sm">
								{#each q?.lines ?? [] as l (l.product_id)}
									<li class="flex justify-between gap-2">
										<span>
											{l.qty} × {l.name}
											<span class="opacity-60">({UNIT_TYPES[l.unit_type]}) · {l.stall_name}</span>
										</span>
										<span class="tabular-nums">{formatPEN(l.line_total)}</span>
									</li>
								{/each}
							</ul>

							<div class="mt-4 space-y-2" role="radiogroup" aria-label="Entrega en {m.marketName}">
								<p class="text-sm font-semibold">¿Cómo recibes tu pedido?</p>
								{#each q?.delivery_options ?? [] as opt (opt.type)}
									{#if opt.available}
										<label
											class="flex cursor-pointer items-center gap-3 rounded-base border p-3 {f.delivery === opt.type
												? 'border-primary-500 bg-primary-500/10'
												: 'border-surface-200-800'}"
										>
											<input class="radio" type="radio" value={opt.type} bind:group={f.delivery} />
											<span class="flex-1">
												{DELIVERY_TYPE[opt.type].icon} {DELIVERY_TYPE[opt.type].label}
												{#if opt.type === 'rappi_delivery' && f.delivery === opt.type && q?.delivery_eta_min}
													<span class="block text-xs opacity-70">Llega en ~{q.delivery_eta_min} min (simulado)</span>
												{/if}
											</span>
											<span class="text-sm font-semibold">
												{opt.fee === 0 ? 'Gratis' : `${opt.estimated ? 'desde ' : ''}${formatPEN(opt.fee)}`}
											</span>
										</label>
									{/if}
								{/each}
							</div>

							{#if f.delivery !== 'pickup_main_gate'}
								<div class="mt-3 grid gap-3 sm:grid-cols-2">
									<label class="label">
										<span class="label-text">Dirección</span>
										<input class="input" autocomplete="street-address" placeholder="Av. La Cultura 123, Wanchaq" bind:value={f.address} />
									</label>
									<label class="label">
										<span class="label-text">Referencia</span>
										<input class="input" placeholder="Frente al parque, puerta verde" bind:value={f.reference} />
									</label>
								</div>
							{/if}

							{#if q && q.issues.length > 0}
								<ul class="mt-3 space-y-1" role="alert">
									{#each q.issues as i, n (n)}
										<li class="card preset-tonal-error p-2 text-sm">{i.message}</li>
									{/each}
								</ul>
								{#if q.issues.some((i) => i.product_id)}
									<a class="anchor mt-1 inline-block text-sm" href={resolve('/carrito')}>Revisar en el carrito</a>
								{/if}
							{/if}

							<dl class="mt-4 space-y-1 border-t border-surface-200-800 pt-3 text-sm">
								<div class="flex justify-between"><dt>Productos</dt><dd>{formatPEN(q?.items_subtotal ?? 0)}</dd></div>
								<div class="flex justify-between"><dt>Envío</dt><dd>{formatPEN(q?.delivery_fee ?? 0)}</dd></div>
								<div class="flex justify-between font-semibold"><dt>Total {m.marketName}</dt><dd>{formatPEN(q?.total ?? 0)}</dd></div>
							</dl>
						{/if}
					</fieldset>
				{/if}
			{/each}

			<fieldset class="card border border-surface-200-800 bg-surface-100-900 p-4">
				<legend class="sr-only">Contacto y pago</legend>
				<label class="label">
					<span class="label-text">Celular de contacto</span>
					<input
						class="input"
						type="tel"
						inputmode="numeric"
						autocomplete="tel-national"
						placeholder="987654321"
						maxlength="16"
						bind:value={phone}
					/>
				</label>
				{#if phone && !phoneOk}
					<p class="mt-1 text-xs text-error-600-400">9 dígitos, empieza con 9.</p>
				{/if}

				<div class="mt-4 space-y-2" role="radiogroup" aria-label="Método de pago">
					<p class="text-sm font-semibold">¿Cómo pagas?</p>
					{#each Object.entries(PAYMENT_METHOD) as [key, label] (key)}
						{@const disabled = key === 'pay_at_market' && !pam?.allowed}
						<label
							class="flex items-start gap-3 rounded-base border p-3 {payment === key
								? 'border-primary-500 bg-primary-500/10'
								: 'border-surface-200-800'} {disabled ? 'cursor-not-allowed opacity-60' : 'cursor-pointer'}"
						>
							<input class="radio mt-1" type="radio" value={key} bind:group={payment} {disabled} />
							<span class="flex-1">
								{key === 'digital_wallet' ? '📱' : '💵'} {label}
								{#if key === 'digital_wallet'}
									<span class="block text-xs opacity-70">Pagas ahora; un solo pago por todos los mercados.</span>
								{:else if pam?.allowed}
									<span class="block text-xs opacity-70">
										Pagas en efectivo al recoger en la puerta principal.
										{#if pam.needs_otp}Te pediremos confirmar tu celular por SMS una vez.{/if}
									</span>
								{:else if pam}
									<span class="block text-xs">
										{#each pam.reasons as r (r.code)}<span class="block">· {r.message}</span>{/each}
									</span>
								{/if}
							</span>
						</label>
					{/each}
					{#if !allPickup}
						<p class="text-xs opacity-70">El pago en mercado solo aplica al recojo en la puerta principal.</p>
					{/if}
				</div>
			</fieldset>

			<div class="card preset-tonal p-4">
				<div class="flex items-baseline justify-between">
					<span class="text-lg font-semibold">Total a pagar</span>
					<span class="text-2xl font-bold" aria-live="polite">{formatPEN(quote?.total ?? 0)}</span>
				</div>
				{#if included.length > 1}
					<p class="mt-1 text-sm opacity-70">
						Se crea un pedido por mercado, cada uno con su propio código de recojo.
					</p>
				{/if}
				{#if error}
					<p class="mt-3 text-sm text-error-600-400" role="alert">{error}</p>
				{/if}
				<button type="submit" class="btn mt-4 w-full preset-filled-primary-500" disabled={!canSubmit}>
					{#if submitting}
						Registrando…
					{:else if loading}
						Calculando…
					{:else if payment === 'pay_at_market'}
						Confirmar y pagar en el mercado
					{:else}
						Continuar al pago · {formatPEN(quote?.total ?? 0)}
					{/if}
				</button>
			</div>
		</form>
	{/if}
</section>

<LoginDialog
	open={loginOpen}
	onclose={() => (loginOpen = false)}
	onsuccess={() => (loginOpen = false)}
/>
<OtpDialog
	open={otpOpen}
	{phone}
	onclose={() => (otpOpen = false)}
	onverified={async () => {
		otpOpen = false;
		await refresh();
		submit();
	}}
/>
