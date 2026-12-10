package services

import (
	"backend/src/config"
	"backend/src/modules/auth/models"
	"backend/src/repository"
	authhandler "backend/src/utils/AuthHandler"
	"backend/src/utils/jwt"
	"backend/src/utils/mail"
	utils "backend/src/utils/redisUtils"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const (
	resetLinkTTL  = 30 * time.Minute
	resetWait     = 2 * time.Minute
	resetDeadline = 2 * time.Second
)

var (
	ErrMailOff   = errors.New("Kata sandi baru lewat email belum aktif. Hubungi kami lewat WhatsApp.")
	ErrResetLink = errors.New("Tautan ini sudah tidak berlaku atau sudah dipakai. Minta tautan baru.")
)

func PasswordResetEnabled() bool {
	return mail.Enabled() && authhandler.FrontendURL() != ""
}

func RequestPasswordReset(input *models.ForgotPasswordRequest) error {
	input.Email = strings.TrimSpace(input.Email)
	if err := validate.Struct(input); err != nil {
		return fmt.Errorf("%w: email tidak valid", ErrValidation)
	}
	if !PasswordResetEnabled() {
		return ErrMailOff
	}
	email := repository.NormalizeEmail(input.Email)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("lupa kata sandi: panic: %v\n%s", r, debug.Stack())
			}
		}()
		if err := sendResetLink(email); err != nil {
			log.Printf("lupa kata sandi: %v", err)
		}
	}()
	return nil
}

func sendResetLink(email string) error {
	var u repository.User
	err := config.DB.Where("lower(email) = ?", email).First(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !resettable(&u) {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), resetDeadline)
	defer cancel()
	first, err := config.RedisClient.SetNX(ctx, resetWaitKey(u.ID), 1, resetWait).Result()
	if err != nil || !first {
		return err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	old, err := config.RedisClient.Get(ctx, resetUserKey(u.ID)).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return err
	}
	pipe := config.RedisClient.TxPipeline()
	if old != "" {
		pipe.Del(ctx, resetKey(old))
	}
	pipe.Set(ctx, resetKey(resetHash(token)), u.ID, resetLinkTTL)
	pipe.Set(ctx, resetUserKey(u.ID), resetHash(token), resetLinkTTL)
	if _, err := pipe.Exec(ctx); err != nil {
		return err
	}
	link := authhandler.FrontendURL() + "/atur-password#token=" + token
	if err := mail.Send(u.Email, "Kata sandi baru untuk akun Station Parfume", resetEmail(u.Name, link)); err != nil {
		return fmt.Errorf("email ke akun %d: %w", u.ID, err)
	}
	return nil
}

func ResetPassword(input *models.ResetPasswordRequest) error {
	if err := validate.Struct(input); err != nil {
		return fmt.Errorf("%w: kata sandi 8 sampai 72 karakter", ErrValidation)
	}
	hashed, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("%w: kata sandi 8 sampai 72 karakter", ErrValidation)
	}
	ctx, cancel := context.WithTimeout(context.Background(), resetDeadline)
	defer cancel()
	id, err := config.RedisClient.GetDel(ctx, resetKey(resetHash(input.Token))).Uint64()
	if errors.Is(err, redis.Nil) {
		return ErrResetLink
	}
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if err := config.RedisClient.Del(ctx, resetUserKey(uint(id))).Err(); err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	var u repository.User
	err = config.DB.First(&u, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrResetLink
	}
	if err != nil {
		return err
	}
	if !resettable(&u) {
		return ErrResetLink
	}
	return config.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&u).Update("password_hash", string(hashed)).Error; err != nil {
			return err
		}
		if err := utils.RevokeUserTokens(u.ID, time.Now().Add(time.Second), time.Second+jwt.RefreshTTL); err != nil {
			return fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
		return nil
	})
}

func resettable(u *repository.User) bool {
	return u.Role == repository.RoleUser && u.Provider == repository.ProviderLocal && u.PasswordHash != nil
}

func resetHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func resetKey(hash string) string { return "password-reset:" + hash }

func resetUserKey(userID uint) string {
	return "password-reset-user:" + strconv.FormatUint(uint64(userID), 10)
}

func resetWaitKey(userID uint) string {
	return "password-reset-wait:" + strconv.FormatUint(uint64(userID), 10)
}

func resetEmail(name, link string) string {
	return "Halo " + name + ",\n\n" +
		"Ada permintaan untuk membuat kata sandi baru bagi akun Station Parfume dengan email ini. " +
		"Buka tautan di bawah untuk membuatnya. Tautan ini berlaku 30 menit dan hanya bisa dipakai sekali.\n\n" +
		link + "\n\n" +
		"Kalau kamu tidak memintanya, abaikan email ini. Kata sandimu tetap yang lama.\n\n" +
		"Station Parfume\n"
}
