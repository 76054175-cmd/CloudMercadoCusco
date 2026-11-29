<script lang="ts">
	import { auth } from '../auth.svelte';

	interface Props {
		open: boolean;
		onclose: () => void;
		onsuccess: () => void;
	}
	let { open, onclose, onsuccess }: Props = $props();

	let dialog: HTMLDialogElement;
	let busy = $state(false);
	let error = $state('');
	let googleOk = $state<boolean | null>(null);

	// Solo en `pnpm dev`: login rápido con los usuarios de prueba de data/seed/users.dev.json.
	const DEV = import.meta.env.DEV;
	const DEV_PASSWORD = import.meta.env.VITE_DEV_PASSWORD ?? '';
	const devUsers = [
		{ email: 'cliente1@qhatu.test', label: 'Cliente con SMS verificado' },
		{ email: 'cliente2@qhatu.test', label: 'Cliente sin SMS (pide código)' }
	];

	$effect(() => {
		if (open && !dialog.open) {
			error = '';
			dialog.showModal();
			if (googleOk === null) auth.googleAvailable().then((ok) => (googleOk = ok));
		} else if (!open && dialog.open) {
			dialog.close();
		}
	});

	async function run(fn: () => Promise<void>) {
		busy = true;
		error = '';
		try {
			await fn();
			onsuccess();
		} catch (e) {
			const msg = e instanceof Error ? e.message : '';
			error = /cancel|closed/i.test(msg)
				? 'Cerraste la ventana de Google antes de terminar.'
				: 'No pudimos iniciar sesión. Intenta de nuevo.';
		} finally {
			busy = false;
		}
	}
</script>

<dialog
	bind:this={dialog}
	onclose={onclose}
	class="m-auto w-[min(26rem,calc(100vw-2rem))] rounded-container bg-surface-50-950 p-0 shadow-2xl backdrop:bg-black/50"
	aria-labelledby="login-title"
>
	<div class="space-y-4 p-6">
		<header>
			<h2 id="login-title" class="h4">Ingresa para pagar</h2>
			<p class="mt-1 text-sm opacity-80">Tu carrito se mantiene tal cual mientras inicias sesión.</p>
		</header>

		<button
			type="button"
			class="btn w-full preset-filled-primary-500"
			disabled={busy || googleOk === false}
			onclick={() => run(() => auth.loginWithGoogle())}
		>
			<span aria-hidden="true">G</span> Continuar con Google
		</button>
		{#if googleOk === false}
			<p class="text-xs opacity-70">
				Google aún no está configurado en este servidor (PocketBase → users → OAuth2).
			</p>
		{/if}

		{#if DEV}
			<div class="space-y-2 rounded-base border border-dashed border-warning-500 p-3">
				<p class="text-xs font-semibold text-warning-700-300">Solo desarrollo · usuarios de prueba</p>
				{#each devUsers as u (u.email)}
					<button
						type="button"
						class="btn btn-sm w-full preset-tonal"
						disabled={busy || !DEV_PASSWORD}
						onclick={() => run(() => auth.loginWithPassword(u.email, DEV_PASSWORD))}
					>
						{u.label}
					</button>
				{/each}
				{#if !DEV_PASSWORD}
					<p class="text-xs opacity-70">Define SEED_DEV_PASSWORD en .env y reinicia la web.</p>
				{/if}
			</div>
		{/if}

		{#if error}
			<p class="text-sm text-error-600-400" role="alert">{error}</p>
		{/if}

		<button type="button" class="btn btn-sm w-full preset-tonal" onclick={onclose}>Cancelar</button>
	</div>
</dialog>
