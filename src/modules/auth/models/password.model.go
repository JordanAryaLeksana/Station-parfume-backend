package models

type ForgotPasswordRequest struct {
	Email string `json:"email" validate:"required,email,max=255"`
}

type ForgotPasswordStatus struct {
	Enabled bool `json:"enabled"`
}

type ResetPasswordRequest struct {
	Token    string `json:"token" validate:"required,max=100"`
	Password string `json:"password" validate:"required,min=8,max=72"`
}
