import { WebDeviceProvider } from './web';
import type { DeviceProvider } from './types';

// v2: elegir CapacitorDeviceProvider cuando Capacitor.isNativePlatform() sea true.
export const device: DeviceProvider = new WebDeviceProvider();
export type { DeviceProvider };
