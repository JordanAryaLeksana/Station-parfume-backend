package models

import "time"

type UserDTORequest struct {
	Name     string `gorm:"not null" json:"name" validate:"required"`
	Email    string `gorm:"not null;uniqueIndex" json:"email" validate:"required,email"`
	Password string `gorm:"not null" json:"password" validate:"required,min=8,max=72"`
	Role     string `gorm:"not null;default:'user'" json:"role"`
	Picture  string `gorm:"" json:"picture"`
}

type PasswordRequest struct {
	Password string `json:"password" validate:"required,min=8,max=72"`
}

type UserQuery struct {
	Role   string `form:"role"`
	Q      string `form:"q"`
	Limit  int    `form:"limit"`
	Offset int    `form:"offset"`
}

type UserDTOResponse struct {
	ID             uint      `json:"id"`
	Name           string    `gorm:"not null" json:"name"`
	Email          string    `gorm:"not null;uniqueIndex" json:"email"`
	Role           string    `gorm:"not null;default:'user'" json:"role"`
	Picture        string    `gorm:"" json:"picture"`
	Provider       string    `gorm:"" json:"provider"`
	Sub            *string   `gorm:"not null;uniqueIndex" json:"sub"`
	CreatedAt      time.Time `json:"created_at"`
	OrderCount     int64     `json:"order_count"`
	OpenOrderCount int64     `json:"open_order_count"`
}
