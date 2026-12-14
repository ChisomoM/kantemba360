// Shapes returned by the KaNtemba360 API (backend/modules/*/models.go).

export interface ApiEnvelope<T> {
  status: number; // 0 = success
  message: string;
  data: T;
}

export interface User {
  id: string;
  tenant_id: string;
  email: string;
  phone?: string;
  first_name: string;
  last_name: string;
  role_slug: string;
}

export interface Session {
  access_token: string;
  refresh_token: string;
  token_type: string;
  expires_in: number;
  user: User;
}

export interface Shop {
  id: string;
  tenant_id: string;
  display_name: string;
  slug: string;
  currency: string;
  contact_phone: string;
  description: string;
  hours: Record<string, unknown>;
  delivery_options: { pickup?: boolean; delivery?: boolean } & Record<string, unknown>;
  tpin: string;
  branch_code: string;
  status: "active" | "suspended" | "closed";
  created_at: string;
  updated_at: string;
}

export interface SignupInput {
  shop_name: string;
  slug?: string;
  first_name: string;
  last_name: string;
  email: string;
  phone: string;
  password: string;
  tpin?: string;
  branch_code?: string;
}

export interface SignupResult {
  shop: Shop;
  session: Session;
}

export type ShopUpdate = Partial<
  Pick<Shop, "display_name" | "contact_phone" | "description" | "hours" | "delivery_options" | "tpin" | "branch_code">
>;
