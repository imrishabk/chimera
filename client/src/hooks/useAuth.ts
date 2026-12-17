import { useEffect, useSyncExternalStore } from 'react';
import {
  ensureAuthBoot,
  getAuthServerSnapshot,
  getAuthSnapshot,
  subscribeAuth,
} from '@/lib/auth';

export function useAuth() {
  const snapshot = useSyncExternalStore(subscribeAuth, getAuthSnapshot, getAuthServerSnapshot);
  useEffect(() => {
    void ensureAuthBoot();
  }, []);
  return snapshot;
}
