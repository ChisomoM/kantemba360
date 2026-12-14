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
  delivery_options: DeliveryOptions;
  tpin: string;
  branch_code: string;
  status: "active" | "suspended" | "closed";
  accepting_orders: boolean;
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
  Pick<
    Shop,
    | "display_name"
    | "contact_phone"
    | "description"
    | "hours"
    | "delivery_options"
    | "tpin"
    | "branch_code"
    | "accepting_orders"
  >
>;

export interface DeliveryOptions {
  pickup?: boolean;
  delivery?: boolean;
  delivery_fee_ngwee?: number;
}

// Catalogue (backend/modules/catalog). Money is in ngwee: K1 = 100 ngwee.

export interface Category {
  id: string;
  name: string;
  sort_order: number;
  is_active: boolean;
  products: number;
}

export interface Variant {
  id: string;
  name: string;
  price_ngwee: number; // the price customers pay for this option
  price_override: boolean; // true when the option has its own price
  stock_qty: number;
  is_active: boolean;
}

export interface ProductImage {
  id: string;
  url: string;
}

export interface Product {
  id: string;
  category_id: string | null;
  name: string;
  description: string;
  price_ngwee: number;
  price: string;
  track_stock: boolean;
  stock_qty: number;
  is_active: boolean;
  sort_order: number;
  unspsc_code: string;
  tax_category: string;
  variants: Variant[];
  images: ProductImage[];
}

export interface VariantInput {
  id?: string;
  name: string;
  price_ngwee?: number | null;
  stock_qty: number;
  is_active?: boolean;
}

export interface ProductInput {
  category_id: string | null;
  name: string;
  description: string;
  price_ngwee: number;
  track_stock: boolean;
  stock_qty: number;
  is_active: boolean;
  variants: VariantInput[];
}

export interface Page<T> {
  items: T[];
  total: number;
}

// Orders (backend/modules/orders).

export type OrderStatus =
  | "draft"
  | "awaiting_payment"
  | "payment_failed"
  | "paid"
  | "preparing"
  | "ready"
  | "completed"
  | "cancelled";

export interface OrderItem {
  product_id: string;
  variant_id: string | null;
  name: string;
  qty: number;
  unit_price_ngwee: number;
  line_total_ngwee: number;
}

export interface OrderEvent {
  from: string;
  to: string;
  actor: string;
  note: string;
  at: string;
}

export interface Order {
  id: string;
  number: number;
  status: OrderStatus;
  customer_name: string;
  customer_wa_id: string;
  subtotal_ngwee: number;
  delivery_fee_ngwee: number;
  total_ngwee: number;
  total: string;
  fulfilment: "pickup" | "delivery";
  address: string;
  note: string;
  placed_at: string;
  items: OrderItem[];
  events?: OrderEvent[];
  next_statuses: OrderStatus[];
}

export type PaymentStatus = "pending" | "succeeded" | "failed" | "expired";

export interface PaymentRequest {
  id: string;
  order_id: string;
  provider: string;
  reference: string;
  msisdn: string;
  amount_ngwee: number;
  status: PaymentStatus;
  failure_reason: string;
  created_at: string;
  expires_at: string;
  completed_at: string | null;
}

// WhatsApp (backend/modules/channels, conversations, templates).

export interface ChannelAccount {
  id: string;
  provider: string;
  phone_number_id: string;
  waba_id: string;
  display_number: string;
  verified_name: string;
  status: string;
  created_at: string;
}

export interface ConnectWhatsAppInput {
  phone_number_id: string;
  waba_id: string;
  access_token: string;
}

export type TemplateStatus = "PENDING" | "APPROVED" | "REJECTED" | "PAUSED" | "DISABLED" | "NOT_SUBMITTED" | string;

export interface MessageTemplate {
  name: string;
  language: string;
  category: string;
  status: TemplateStatus;
  reason: string;
  error: string;
  updated_at: string;
}

export interface Conversation {
  id: string;
  mode: "bot" | "human";
  customer_id: string;
  customer_name: string;
  customer_wa_id: string;
  window_open: boolean;
  window_expires_at: string | null;
  last_message_at: string | null;
  last_message: string;
  last_direction: "inbound" | "outbound" | "";
}

export interface ChatMessage {
  id: string;
  direction: "inbound" | "outbound";
  type: string;
  body: string;
  status: string;
  error?: string;
  sent_by_user_id?: string;
  sent_at: string;
}

// Team (backend/modules/staff).

export type Role = "owner" | "staff";

export interface Member {
  id: string;
  first_name: string;
  last_name: string;
  email: string;
  phone: string;
  role: Role;
  is_active: boolean;
  invited: boolean;
  is_you: boolean;
  created_at: string;
}

export interface MemberInput {
  first_name?: string;
  last_name?: string;
  email?: string;
  phone?: string;
  role?: Role;
  is_active?: boolean;
}

export interface AddedMember {
  member: Member;
  invite_link: string;
}
