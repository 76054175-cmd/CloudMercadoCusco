import { sha256Hex, type DeviceProvider } from './types';

const KEY = 'qhatu.device.v1';

/**
 * v1 (web): UUID v4 generado la primera vez y guardado en localStorage.
 * Es fácil de falsificar (borrar datos del navegador); se acepta porque la v1 es simulada.
 */
export class WebDeviceProvider implements DeviceProvider {
	readonly name = 'web';
	#hash: Promise<string> | null = null;

	getDeviceHash(): Promise<string> {
		this.#hash ??= sha256Hex(this.#uuid());
		return this.#hash;
	}

	#uuid(): string {
		try {
			let id = localStorage.getItem(KEY);
			if (!id) {
				id = crypto.randomUUID();
				localStorage.setItem(KEY, id);
			}
			return id;
		} catch {
			// Sin localStorage (modo privado estricto): un id por sesión de pestaña.
			return crypto.randomUUID();
		}
	}
}
