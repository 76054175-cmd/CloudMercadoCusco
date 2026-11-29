import type { AuthRecord } from 'pocketbase';
import { pb } from './pb';

export interface UserRecord {
	id: string;
	email: string;
	name: string;
	avatar: string;
	role: 'customer' | 'vendor' | 'hub_operator' | 'admin';
	phone: string;
	sms_verified: boolean;
	trust_score: number;
	is_blocked: boolean;
	collectionId: string;
	collectionName: string;
}

class Auth {
	record = $state<UserRecord | null>(pb.authStore.isValid ? (pb.authStore.record as unknown as UserRecord) : null);

	isLoggedIn = $derived(this.record !== null);
	isCustomer = $derived(this.record?.role === 'customer');
	displayName = $derived(this.record ? this.record.name || this.record.email.split('@')[0] : '');

	constructor() {
		pb.authStore.onChange((_token, rec: AuthRecord) => {
			this.record = pb.authStore.isValid && rec ? (rec as unknown as UserRecord) : null;
		});
	}

	/** Recarga el usuario desde el servidor (p. ej. tras verificar el SMS). */
	async refresh() {
		if (!pb.authStore.isValid) return;
		try {
			await pb.collection('users').authRefresh();
		} catch {
			pb.authStore.clear();
		}
	}

	async loginWithGoogle() {
		await pb.collection('users').authWithOAuth2({ provider: 'google' });
	}

	async loginWithPassword(email: string, password: string) {
		await pb.collection('users').authWithPassword(email, password);
	}

	async googleAvailable(): Promise<boolean> {
		try {
			const methods = await pb.collection('users').listAuthMethods();
			return methods.oauth2.enabled && methods.oauth2.providers.some((p) => p.name === 'google');
		} catch {
			return false;
		}
	}

	logout() {
		pb.authStore.clear();
	}
}

export const auth = new Auth();
