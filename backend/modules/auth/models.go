package auth

// LoginRequest is the request body for login. The shop comes from the
// X-Tenant header (the shop's slug).
type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// LoginResponse is returned by login, refresh and shop signup.
type LoginResponse struct {
	AccessToken  string  `json:"access_token"`
	RefreshToken string  `json:"refresh_token"`
	TokenType    string  `json:"token_type"` // always "Bearer"
	ExpiresIn    int64   `json:"expires_in"` // access token lifetime in seconds
	User         UserDTO `json:"user"`
}

// UserDTO is a DTO for user data.
type UserDTO struct {
	ID        string  `json:"id"`
	TenantID  string  `json:"tenant_id"`
	Email     string  `json:"email"`
	Phone     *string `json:"phone,omitempty"`
	FirstName string  `json:"first_name"`
	LastName  string  `json:"last_name"`
	RoleSlug  string  `json:"role_slug"`
}

// RefreshTokenRequest is the request body for refresh and logout.
type RefreshTokenRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// PasswordResetRequest is the request body for forgot-password.
type PasswordResetRequest struct {
	Email string `json:"email"`
}

// ResetPasswordRequest is the request body for reset-password.
type ResetPasswordRequest struct {
	Token       string `json:"token"`
	NewPassword string `json:"new_password"`
}
