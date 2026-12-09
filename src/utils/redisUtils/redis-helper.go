// Package utils: blacklist jti token di Redis (logout & rotasi refresh token),
// dan pencabutan semua token satu akun (kata sandi diganti staf, akun dihapus).
package utils

import (
	"backend/src/config"
	"context"
	"strconv"
	"time"
)

const redisTimeout = 2 * time.Second

func key(jti string) string { return "blacklist:" + jti }

func userKey(userID uint) string {
	return "revoked-before:" + strconv.FormatUint(uint64(userID), 10)
}

// BlacklistJti mencabut token (jti) sampai token itu kedaluwarsa sendiri.
func BlacklistJti(jti string, ttl time.Duration) error {
	if ttl <= 0 {
		return nil // sudah kedaluwarsa, tidak perlu dicatat
	}
	ctx, cancel := context.WithTimeout(context.Background(), redisTimeout)
	defer cancel()
	return config.RedisClient.Set(ctx, key(jti), "revoked", ttl).Err()
}

// IsTokenRevoked: true kalau jti-nya di-blacklist, atau token dibuat sebelum
// batas yang dipasang RevokeUserTokens untuk akun itu. Error Redis dikembalikan
// apa adanya; pemanggil harus fail-closed (menolak request), bukan meloloskan token.
func IsTokenRevoked(jti string, userID uint, issuedAt time.Time) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), redisTimeout)
	defer cancel()
	values, err := config.RedisClient.MGet(ctx, key(jti), userKey(userID)).Result()
	if err != nil {
		return false, err
	}
	if values[0] != nil {
		return true, nil
	}
	before, ok := values[1].(string)
	if !ok {
		return false, nil
	}
	cutoff, err := strconv.ParseInt(before, 10, 64)
	if err != nil {
		return false, err
	}
	return issuedAt.Unix() < cutoff, nil
}

func RevokeUserTokens(userID uint, before time.Time, ttl time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), redisTimeout)
	defer cancel()
	return config.RedisClient.Set(ctx, userKey(userID), before.Unix(), ttl).Err()
}

// ConsumeJti menandai jti sebagai terpakai secara ATOMIK (SET NX). true = baru
// dipakai sekarang; false = sudah pernah dipakai / dicabut. Dipakai untuk rotasi
// refresh token: refresh token yang sama tidak bisa dipakai dua kali, termasuk
// oleh dua request bersamaan.
func ConsumeJti(jti string, ttl time.Duration) (bool, error) {
	if ttl <= 0 {
		ttl = time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), redisTimeout)
	defer cancel()
	return config.RedisClient.SetNX(ctx, key(jti), "used", ttl).Result()
}
