import type { RecordModel } from 'pocketbase';
import type { Section, UnitType } from './constants';

export interface Market extends RecordModel {
	name: string;
	slug: string;
	code_prefix: string;
	bubble_icon: string;
	active: boolean;
	hub_location_desc: string;
	open_time: string;
	close_time: string;
	has_own_delivery: boolean;
	delivery_fee: number;
	rappi_enabled: boolean;
}

export interface MetricsSummary {
	quality: number;
	exact_weight: number;
	hygiene: number;
	speed: number;
	overall: number;
	total_votes: number;
}

export interface Stall extends RecordModel {
	market_id: string;
	owner_user_id: string;
	name: string;
	stall_number: string;
	section: Section;
	active: boolean;
	metrics_summary: MetricsSummary | null;
	expand?: {
		market_id?: Market;
	};
}

export interface CatalogItem extends RecordModel {
	name: string;
	section: Section;
	default_image: string;
}

export interface Product extends RecordModel {
	stall_id: string;
	catalog_item_id: string;
	name: string;
	image: string;
	price: number;
	in_stock: boolean;
	unit_type: UnitType;
	expand?: {
		stall_id?: Stall;
		catalog_item_id?: CatalogItem;
	};
}

export interface AppSetting extends RecordModel {
	key: string;
	value: unknown;
}

export interface OrderLine {
	product_id: string;
	name: string;
	unit_type: import('./constants').UnitType;
	qty: number;
	unit_price: number;
	line_total: number;
	status: 'pending' | 'accepted' | 'rejected';
}

export interface Order extends RecordModel {
	checkout_group_id: string;
	customer_id: string;
	market_id: string;
	business_date: string;
	customer_short_id: string;
	delivery_type: import('./constants').DeliveryType;
	delivery_address: string;
	delivery_reference: string;
	contact_phone: string;
	payment_method: import('./constants').PaymentMethod;
	payment_status: keyof typeof import('./constants').PAYMENT_STATUS;
	status: import('./constants').OrderStatus;
	items_subtotal: number;
	delivery_fee: number;
	total_amount: number;
	refund_amount: number;
	pickup_deadline: string;
	expand?: { market_id?: Market };
}

export interface SubOrder extends RecordModel {
	order_id: string;
	stall_id: string;
	customer_short_id: string;
	items: OrderLine[];
	subtotal: number;
	rejected_amount: number;
	status: keyof typeof import('./constants').SUB_ORDER_STATUS;
	expand?: { stall_id?: Stall };
}

export interface Refund extends RecordModel {
	order_id: string;
	amount: number;
	reason: 'item_rejected' | 'stall_rejected' | 'customer_cancelled' | 'vendor_timeout';
	status: 'pending' | 'processed' | 'not_applicable';
}
