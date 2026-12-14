import { api } from "./client";
import type { Session, Shop, ShopUpdate, SignupInput, SignupResult, User } from "./types";

export const authApi = {
  login: (shopSlug: string, email: string, password: string) =>
    api<Session>("auth/login", { method: "POST", tenant: shopSlug, auth: false, body: { email, password } }),
  logout: (refreshToken: string) =>
    api<null>("auth/logout", { method: "POST", auth: false, body: { refresh_token: refreshToken } }),
  forgotPassword: (shopSlug: string, email: string) =>
    api<null>("auth/forgot-password", { method: "POST", tenant: shopSlug, auth: false, body: { email } }),
  resetPassword: (token: string, newPassword: string) =>
    api<null>("auth/reset-password", { method: "POST", auth: false, body: { token, new_password: newPassword } }),
  me: () => api<User>("auth/me"),
};

export const shopsApi = {
  signup: (input: SignupInput) => api<SignupResult>("shops/signup", { method: "POST", auth: false, body: input }),
  mine: () => api<Shop>("shops/me"),
  update: (changes: ShopUpdate) => api<Shop>("shops/me", { method: "PUT", body: changes }),
};
