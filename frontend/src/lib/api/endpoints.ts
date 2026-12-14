import { api } from "./client";
import type {
  Category,
  Order,
  OrderStatus,
  Page,
  PaymentRequest,
  Product,
  ProductInput,
  Session,
  Shop,
  ShopUpdate,
  SignupInput,
  SignupResult,
  User,
} from "./types";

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

export const catalogApi = {
  categories: () => api<Category[]>("categories"),
  createCategory: (name: string) => api<Category>("categories", { method: "POST", body: { name } }),
  renameCategory: (id: string, name: string) => api<Category>(`categories/${id}`, { method: "PUT", body: { name } }),
  deleteCategory: (id: string) => api<null>(`categories/${id}`, { method: "DELETE" }),
  products: (params: { category_id?: string; q?: string; offset?: number; limit?: number } = {}) => {
    const qs = new URLSearchParams();
    Object.entries(params).forEach(([k, v]) => v !== undefined && v !== "" && qs.set(k, String(v)));
    return api<Page<Product>>(`products${qs.size ? `?${qs}` : ""}`);
  },
  product: (id: string) => api<Product>(`products/${id}`),
  createProduct: (input: ProductInput) => api<Product>("products", { method: "POST", body: input }),
  updateProduct: (id: string, input: ProductInput) => api<Product>(`products/${id}`, { method: "PUT", body: input }),
  deleteProduct: (id: string) => api<null>(`products/${id}`, { method: "DELETE" }),
  uploadImage: (id: string, file: File) => {
    const form = new FormData();
    form.append("file", file);
    return api<Product>(`products/${id}/images`, { method: "POST", form });
  },
  deleteImage: (id: string, imageId: string) => api<Product>(`products/${id}/images/${imageId}`, { method: "DELETE" }),
};

export const ordersApi = {
  list: (status?: string, offset = 0, limit = 50) => {
    const qs = new URLSearchParams({ offset: String(offset), limit: String(limit) });
    if (status) qs.set("status", status);
    return api<Page<Order>>(`orders?${qs}`);
  },
  get: (id: string) => api<Order>(`orders/${id}`),
  move: (id: string, status: OrderStatus, note = "") =>
    api<Order>(`orders/${id}/status`, { method: "PUT", body: { status, note } }),
  payments: (id: string) => api<PaymentRequest[]>(`orders/${id}/payments`),
  /** Sends the customer a mobile money prompt. An empty number reuses the last one, else their WhatsApp number. */
  requestPayment: (id: string, msisdn = "") =>
    api<PaymentRequest>(`orders/${id}/payments`, { method: "POST", body: { msisdn } }),
};
