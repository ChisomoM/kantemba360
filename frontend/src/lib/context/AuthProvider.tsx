import { useCallback, useEffect, useMemo, useState, type ReactNode } from "react";
import { AuthContext, type AuthContextValue } from "./AuthContext";
import { getStoredSession, onSessionChange, setStoredSession, type StoredSession } from "@/lib/api/client";
import { authApi, shopsApi } from "@/lib/api/endpoints";
import type { SignupInput } from "@/lib/api/types";

export function AuthProvider({ children }: { children: ReactNode }) {
  const [stored, setStored] = useState<StoredSession | null>(() => getStoredSession());
  const [isLoading, setIsLoading] = useState(() => getStoredSession() !== null);

  // Follow changes made by the API client (token refresh, forced sign-out).
  useEffect(() => onSessionChange(setStored), []);

  // On load, check the saved session still works (refreshing it if needed).
  useEffect(() => {
    if (!getStoredSession()) return;
    authApi
      .me()
      .then((user) => {
        const latest = getStoredSession();
        if (latest) setStoredSession({ ...latest, session: { ...latest.session, user } });
      })
      .catch(() => setStoredSession(null))
      .finally(() => setIsLoading(false));
  }, []);

  const login = useCallback(async (shopSlug: string, email: string, password: string) => {
    const slug = shopSlug.trim().toLowerCase();
    const session = await authApi.login(slug, email.trim(), password);
    setStoredSession({ session, shopSlug: slug });
  }, []);

  const loginWithCode = useCallback(async (shopSlug: string, phone: string, code: string) => {
    const slug = shopSlug.trim().toLowerCase();
    const session = await authApi.loginWithWhatsAppCode(slug, phone.trim(), code.trim());
    setStoredSession({ session, shopSlug: slug });
  }, []);

  const signup = useCallback(async (input: SignupInput) => {
    const result = await shopsApi.signup(input);
    setStoredSession({ session: result.session, shopSlug: result.shop.slug });
  }, []);

  const logout = useCallback(async () => {
    const refreshToken = getStoredSession()?.session.refresh_token;
    setStoredSession(null);
    if (refreshToken) {
      await authApi.logout(refreshToken).catch(() => undefined);
    }
  }, []);

  const value = useMemo<AuthContextValue>(
    () => ({
      user: stored?.session.user ?? null,
      shopSlug: stored?.shopSlug ?? null,
      isAuthenticated: stored !== null,
      isLoading,
      login,
      loginWithCode,
      signup,
      logout,
    }),
    [stored, isLoading, login, loginWithCode, signup, logout],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}
