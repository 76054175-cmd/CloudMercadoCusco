/**
 * Identificación del dispositivo para el antifraude de "Pago en mercado" (arquitectura §4.1).
 * Siempre se envía al servidor el SHA-256 en hex, nunca el identificador en claro.
 */
export interface DeviceProvider {
	readonly name: string;
	/** SHA-256 (hex, 64 caracteres) del identificador del dispositivo. */
	getDeviceHash(): Promise<string>;
}

export async function sha256Hex(text: string): Promise<string> {
	const data = new TextEncoder().encode(text);
	const digest = await crypto.subtle.digest('SHA-256', data);
	return [...new Uint8Array(digest)].map((b) => b.toString(16).padStart(2, '0')).join('');
}
