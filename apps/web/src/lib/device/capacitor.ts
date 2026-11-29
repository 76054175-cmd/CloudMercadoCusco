import type { DeviceProvider } from './types';

/**
 * v2 (móvil): usará `Device.getId()` de @capacitor/device
 * (Android_ID / iOS identifierForVendor) y lo enviará como SHA-256.
 *
 * Stub: la v1 es solo web. Al activar Capacitor:
 *   import { Device } from '@capacitor/device';
 *   const { identifier } = await Device.getId();
 *   return sha256Hex(identifier);
 */
export class CapacitorDeviceProvider implements DeviceProvider {
	readonly name = 'capacitor';

	getDeviceHash(): Promise<string> {
		return Promise.reject(new Error('CapacitorDeviceProvider: disponible en la v2 (app móvil).'));
	}
}
