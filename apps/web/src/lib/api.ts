import { ClientResponseError } from 'pocketbase';
import { device } from './device';
import { pb } from './pb';

/** Error de negocio de /api/qhatu/* con su código estable. */
export class ApiError extends Error {
	constructor(
		public status: number,
		public code: string,
		message: string,
		public data: Record<string, unknown> = {}
	) {
		super(message);
	}
}

/** Llama a una ruta del core (/api/qhatu/...) enviando el hash del dispositivo. */
export async function qhatu<T>(path: string, opts: { method?: string; body?: unknown } = {}): Promise<T> {
	const headers: Record<string, string> = {};
	try {
		headers['X-Device-Id'] = await device.getDeviceHash();
	} catch {
		// Sin crypto.subtle (http no seguro): el servidor lo rechazará donde sea necesario.
	}
	try {
		return await pb.send<T>(`/api/qhatu${path}`, {
			method: opts.method ?? 'POST',
			body: opts.body,
			headers
		});
	} catch (err) {
		if (err instanceof ClientResponseError) {
			const r = (err.response ?? {}) as Record<string, unknown>;
			throw new ApiError(
				err.status,
				String(r.code ?? 'error'),
				String(r.message ?? 'No pudimos completar la operación.'),
				r
			);
		}
		throw err;
	}
}
