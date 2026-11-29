// Mantener en sync con backend/core/migrations/helpers.go

export const SECTIONS = {
	verduras: { label: 'Verduras', icon: '🥬' },
	carnes_aves: { label: 'Carnes y aves', icon: '🍗' },
	abarrotes: { label: 'Abarrotes', icon: '🛒' },
	quesos_lacteos: { label: 'Quesos y lácteos', icon: '🧀' },
	frutas: { label: 'Frutas', icon: '🍌' },
	otros: { label: 'Otros', icon: '🧺' }
} as const;
export type Section = keyof typeof SECTIONS;

export const UNIT_TYPES = {
	kg: 'kg',
	medio_kg: '½ kg',
	cuarto_kg: '¼ kg',
	atado: 'atado',
	manojo: 'manojo',
	unidad: 'unidad',
	porcion: 'porción'
} as const;
export type UnitType = keyof typeof UNIT_TYPES;

export const formatPEN = (n: number) =>
	new Intl.NumberFormat('es-PE', { style: 'currency', currency: 'PEN' }).format(n);

export const ORDER_STATUS = {
	created: { label: 'Esperando pago', tone: 'preset-tonal-warning' },
	preparing_in_stalls: { label: 'Preparando en los puestos', tone: 'preset-tonal-primary' },
	ready_at_main_gate: { label: 'Listo en la puerta', tone: 'preset-filled-success-500' },
	dispatched: { label: 'En camino', tone: 'preset-tonal-tertiary' },
	completed: { label: 'Entregado', tone: 'preset-tonal-success' },
	cancelled: { label: 'Cancelado', tone: 'preset-tonal-error' },
	no_show: { label: 'No recogido', tone: 'preset-tonal-error' }
} as const;
export type OrderStatus = keyof typeof ORDER_STATUS;

export const PAYMENT_METHOD = {
	digital_wallet: 'Billetera digital (Yape/Plin)',
	pay_at_market: 'Pago en el mercado'
} as const;
export type PaymentMethod = keyof typeof PAYMENT_METHOD;

export const PAYMENT_STATUS = {
	pending: 'Pendiente',
	paid: 'Pagado',
	verified_at_gate: 'Cobrado en puerta',
	partially_refunded: 'Reembolso parcial',
	refunded: 'Reembolsado',
	failed_fraud: 'Rechazado'
} as const;

export const DELIVERY_TYPE = {
	pickup_main_gate: { label: 'Recojo en la puerta principal', icon: '🚪' },
	market_delivery: { label: 'Delivery del mercado', icon: '🛵' },
	rappi_delivery: { label: 'Envío por Rappi', icon: '📦' }
} as const;
export type DeliveryType = keyof typeof DELIVERY_TYPE;

export const SUB_ORDER_STATUS = {
	pending_vendor: 'Esperando al puesto',
	preparing: 'Preparando',
	delivered_to_main_gate: 'En la puerta',
	rejected: 'Rechazado'
} as const;
