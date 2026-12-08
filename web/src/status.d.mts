export interface ServiceStatus {
  service: string;
  version: string;
  live: boolean;
  ready: false;
  status: 'development';
}
export const MAX_STATUS_BYTES: number;
export function validateStatus(data: unknown, expectedService: string): ServiceStatus;
export function fetchStatus(expectedService: string, options?: {
  signal?: AbortSignal;
  request?: typeof fetch;
  timeoutMs?: number;
}): Promise<ServiceStatus>;
