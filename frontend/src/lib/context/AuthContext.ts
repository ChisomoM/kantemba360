// Separate file so Vite Fast Refresh keeps working.
import { createContext } from "react";
import type { SignupInput, User } from "@/lib/api/types";

export interface AuthContextValue {
  user: User | null;
  shopSlug: string | null;
  isAuthenticated: boolean;
  isLoading: boolean;
  login: (shopSlug: string, email: string, password: string) => Promise<void>;
  loginWithCode: (shopSlug: string, phone: string, code: string) => Promise<void>;
  signup: (input: SignupInput) => Promise<void>;
  logout: () => Promise<void>;
}

export const AuthContext = createContext<AuthContextValue | undefined>(undefined);
