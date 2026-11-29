<script lang="ts">
	import { resolve } from '$app/paths';
	import { auth } from '#lib/auth.svelte.js';
	import LoginDialog from '#lib/components/LoginDialog.svelte';
	import { pb } from '#lib/pb.js';

	// Panel de la demostración académica (rama aws-academico): muestra el EC2 donde corre
	// la app y el contenido del bucket S3 (imágenes, respaldos y releases).
	interface S3Object {
		key: string;
		size: number;
		last_modified: string;
	}
	interface Section {
		total: number;
		objects: S3Object[];
		error?: string;
	}
	interface Status {
		enabled: boolean;
		bucket: string;
		region: string;
		instance: Record<string, string>;
		images?: Section;
		backups?: Section;
		releases?: Section;
	}

	let status = $state<Status | null>(null);
	let error = $state('');
	let backingUp = $state(false);
	let lastBackup = $state('');
	let loginOpen = $state(false);

	async function load() {
		error = '';
		try {
			status = await pb.send<Status>('/api/qhatu/aws/status', { method: 'GET' });
		} catch {
			error = 'No pudimos leer el estado de AWS.';
		}
	}

	async function backup() {
		backingUp = true;
		lastBackup = '';
		try {
			const obj = await pb.send<S3Object>('/api/qhatu/aws/backup', { method: 'POST' });
			lastBackup = `Respaldo subido: ${obj.key} (${kb(obj.size)})`;
			await load();
		} catch (e) {
			lastBackup = 'El respaldo falló: ' + ((e as { response?: { message?: string } }).response?.message ?? '');
		} finally {
			backingUp = false;
		}
	}

	const kb = (n: number) => (n > 1048576 ? `${(n / 1048576).toFixed(1)} MB` : `${Math.max(1, Math.round(n / 1024))} KB`);
	const when = (s: string) =>
		new Intl.DateTimeFormat('es-PE', { dateStyle: 'short', timeStyle: 'medium', timeZone: 'America/Lima' }).format(
			new Date(s)
		);

	// Carga al entrar como administrador (también justo después de iniciar sesión aquí).
	$effect(() => {
		if (auth.isAdmin && !status) load();
	});

	const sections = $derived(
		status?.enabled
			? [
					{ key: 'images', title: '🖼️ Imágenes de productos', hint: 'Se copian solas al subir una foto en el panel /_/.', data: status.images },
					{ key: 'backups', title: '💾 Respaldos de la base de datos', hint: 'Diario a las 03:00 (Lima) o con el botón.', data: status.backups },
					{ key: 'releases', title: '📦 Versiones desplegadas', hint: 'Las sube deploy-aws.sh; el EC2 las descarga al iniciar.', data: status.releases }
				]
			: []
	);
</script>

<svelte:head>
	<title>AWS · QhatuDigital</title>
</svelte:head>

<section class="mx-auto max-w-4xl px-4 py-6">
	<h1 class="h2">☁️ Infraestructura AWS</h1>
	<p class="mt-1 text-sm opacity-80">Demostración académica: Amazon EC2 + Amazon S3 (AWS Academy).</p>

	{#if !auth.isAdmin}
		<div class="mt-6 card space-y-3 preset-tonal-warning p-4">
			<p>
				Solo para administradores.
				{#if auth.isLoggedIn}Entraste como {auth.displayName}; cambia al usuario «Administrador».{/if}
			</p>
			<div class="flex flex-wrap gap-2">
				<button type="button" class="btn btn-sm preset-filled-primary-500" onclick={() => (loginOpen = true)}>
					Entrar como administrador
				</button>
				<a class="btn btn-sm preset-tonal" href={resolve('/')}>Volver</a>
			</div>
		</div>
	{:else if error}
		<p class="mt-6 card preset-tonal-error p-4" role="alert">{error}</p>
	{:else if !status}
		<p class="mt-6 opacity-70">Cargando…</p>
	{:else}
		<div class="mt-6 grid gap-4 sm:grid-cols-2">
			<article class="card border border-surface-200-800 bg-surface-100-900 p-4">
				<h2 class="h4">🖥️ Amazon EC2</h2>
				{#if status.instance.id}
					<dl class="mt-2 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-sm">
						<dt class="opacity-70">Instancia</dt><dd class="font-mono">{status.instance.id}</dd>
						<dt class="opacity-70">Tipo</dt><dd>{status.instance.type}</dd>
						<dt class="opacity-70">Zona</dt><dd>{status.instance.zone}</dd>
						<dt class="opacity-70">URL</dt><dd class="break-all">{status.instance.public}</dd>
						<dt class="opacity-70">Versión</dt><dd class="font-mono text-xs">{status.instance.released}</dd>
					</dl>
				{:else}
					<p class="mt-2 text-sm opacity-70">No se está ejecutando en EC2 (entorno local).</p>
				{/if}
			</article>
			<article class="card border border-surface-200-800 bg-surface-100-900 p-4">
				<h2 class="h4">🪣 Amazon S3</h2>
				{#if status.enabled}
					<dl class="mt-2 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-sm">
						<dt class="opacity-70">Bucket</dt><dd class="font-mono break-all">{status.bucket}</dd>
						<dt class="opacity-70">Región</dt><dd>{status.region}</dd>
						<dt class="opacity-70">Credenciales</dt><dd>Rol del laboratorio (sin claves en el código)</dd>
					</dl>
					<button type="button" class="btn btn-sm mt-3 preset-filled-primary-500" disabled={backingUp} onclick={backup}>
						{backingUp ? 'Respaldando…' : 'Respaldar base de datos ahora'}
					</button>
					{#if lastBackup}<p class="mt-2 text-sm" role="status">{lastBackup}</p>{/if}
				{:else}
					<p class="mt-2 text-sm opacity-70">S3 desactivado (falta QHATU_S3_BUCKET).</p>
				{/if}
			</article>
		</div>

		{#each sections as s (s.key)}
			<article class="mt-6">
				<div class="flex flex-wrap items-baseline justify-between gap-2">
					<h2 class="h4">{s.title}</h2>
					<span class="text-sm opacity-70">{s.data?.total ?? 0} objetos</span>
				</div>
				<p class="text-xs opacity-70">{s.hint}</p>
				{#if s.data?.error}
					<p class="mt-2 card preset-tonal-error p-2 text-sm">{s.data.error}</p>
				{:else if !s.data?.objects.length}
					<p class="mt-2 text-sm opacity-60">Vacío.</p>
				{:else}
					<ul class="mt-2 divide-y divide-surface-200-800 rounded-base border border-surface-200-800 text-sm">
						{#each s.data.objects as o (o.key)}
							<li class="flex flex-wrap justify-between gap-2 px-3 py-2">
								<span class="font-mono text-xs break-all">s3://{status.bucket}/{o.key}</span>
								<span class="text-xs whitespace-nowrap opacity-70">{kb(o.size)} · {when(o.last_modified)}</span>
							</li>
						{/each}
					</ul>
				{/if}
			</article>
		{/each}

		<button type="button" class="btn btn-sm mt-6 preset-tonal" onclick={load}>Actualizar</button>
	{/if}
</section>

<LoginDialog open={loginOpen} onclose={() => (loginOpen = false)} onsuccess={() => (loginOpen = false)} />
