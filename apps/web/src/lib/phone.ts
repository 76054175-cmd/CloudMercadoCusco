/** Celular peruano de 9 dígitos: "+51 987 654 321" -> "987654321". "" si no es válido. */
export function normalizePhone(s: string): string {
	let d = s.replace(/\D/g, '');
	if (d.length === 11 && d.startsWith('51')) d = d.slice(2);
	return /^9\d{8}$/.test(d) ? d : '';
}
