<script lang="ts">
	import { ApiError, qhatu } from '../api';
	import { auth } from '../auth.svelte';
	import { normalizePhone } from '../phone';

	interface Props {
		open: boolean;
		phone: string;
		onclose: () => void;
		onverified: () => void;
	}
	let { open, phone, onclose, onverified }: Props = $props();

	let dialog: HTMLDialogElement;
	let step = $state<'phone' | 'code'>('phone');
	let tel = $state('');
	let code = $state('');
	let busy = $state(false);
	let error = $state('');
	let devCode = $state('');
	let resendIn = $state(0);
	let timer: ReturnType<typeof setInterval> | undefined;

	$effect(() => {
		if (open && !dialog.open) {
			tel = normalizePhone(phone) || phone;
			step = 'phone';
			code = '';
			error = '';
			devCode = '';
			dialog.showModal();
		} else if (!open && dialog.open) {
			dialog.close();
		}
	});

	$effect(() => () => clearInterval(timer));

	function countdown(sec: number) {
		resendIn = sec;
		clearInterval(timer);
		timer = setInterval(() => {
			resendIn = Math.max(0, resendIn - 1);
			if (resendIn === 0) clearInterval(timer);
		}, 1000);
	}

	async function send() {
		busy = true;
		error = '';
		try {
			const res = await qhatu<{ resend_in?: number; dev_code?: string; already_verified?: boolean }>(
				'/otp/send',
				{ body: { phone: normalizePhone(tel) || tel } }
			);
			if (res.already_verified) {
				await auth.refresh();
				return onverified();
			}
			devCode = res.dev_code ?? '';
			step = 'code';
			countdown(res.resend_in ?? 60);
		} catch (e) {
			if (e instanceof ApiError && e.code === 'resend_wait') {
				step = 'code';
				countdown(Number(e.data.retry_in ?? 60));
			} else {
				error = e instanceof ApiError ? e.message : 'No pudimos enviar el código.';
			}
		} finally {
			busy = false;
		}
	}

	async function verify() {
		busy = true;
		error = '';
		try {
			await qhatu('/otp/verify', { body: { code } });
			await auth.refresh();
			onverified();
		} catch (e) {
			if (e instanceof ApiError) {
				error =
					e.code === 'invalid_code'
						? `Código incorrecto. Te quedan ${e.data.attempts_left} intento(s).`
						: e.message;
				if (e.code === 'expired' || e.code === 'too_many_attempts') {
					step = 'phone';
					code = '';
				}
			} else {
				error = 'No pudimos verificar el código.';
			}
		} finally {
			busy = false;
		}
	}
</script>

<dialog
	bind:this={dialog}
	onclose={onclose}
	class="m-auto w-[min(26rem,calc(100vw-2rem))] rounded-container bg-surface-50-950 p-0 shadow-2xl backdrop:bg-black/50"
	aria-labelledby="otp-title"
>
	<div class="space-y-4 p-6">
		<header>
			<h2 id="otp-title" class="h4">Confirma tu celular</h2>
			<p class="mt-1 text-sm opacity-80">
				Para pagar en el mercado necesitamos verificar tu número una sola vez.
			</p>
		</header>

		{#if step === 'phone'}
			<form class="space-y-3" onsubmit={(e) => (e.preventDefault(), send())}>
				<label class="label">
					<span class="label-text">Celular</span>
					<input
						class="input"
						type="tel"
						inputmode="numeric"
						autocomplete="tel-national"
						placeholder="987654321"
						maxlength="16"
						required
						bind:value={tel}
					/>
				</label>
				<button type="submit" class="btn w-full preset-filled-primary-500" disabled={busy}>
					Enviar código por SMS
				</button>
			</form>
		{:else}
			<form class="space-y-3" onsubmit={(e) => (e.preventDefault(), verify())}>
				<p class="text-sm">Enviamos un código de 6 dígitos al <strong>{tel}</strong>.</p>
				{#if devCode}
					<p class="card preset-tonal-warning p-2 text-sm">
						SMS simulado · tu código es <strong class="tracking-widest">{devCode}</strong>
					</p>
				{/if}
				<label class="label">
					<span class="label-text">Código</span>
					<input
						class="input text-center text-2xl tracking-[0.5em]"
						inputmode="numeric"
						autocomplete="one-time-code"
						pattern={'[0-9]{4,8}'}
						maxlength="8"
						required
						bind:value={code}
					/>
				</label>
				<button type="submit" class="btn w-full preset-filled-primary-500" disabled={busy}>
					Verificar
				</button>
				<div class="flex justify-between text-sm">
					<button type="button" class="anchor" onclick={() => (step = 'phone')}>Cambiar número</button>
					<button type="button" class="anchor" disabled={resendIn > 0 || busy} onclick={send}>
						{resendIn > 0 ? `Reenviar en ${resendIn} s` : 'Reenviar código'}
					</button>
				</div>
			</form>
		{/if}

		{#if error}
			<p class="text-sm text-error-600-400" role="alert">{error}</p>
		{/if}

		<button type="button" class="btn btn-sm w-full preset-tonal" onclick={onclose}>Cancelar</button>
	</div>
</dialog>
