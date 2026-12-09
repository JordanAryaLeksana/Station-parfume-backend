package services

import (
	"backend/src/config"
	"backend/src/modules/user/models"
	"backend/src/repository"
	"backend/src/utils/jwt"
	utils "backend/src/utils/redisUtils"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

var validate = validator.New()

var (
	ErrNotFound    = errors.New("not found")
	ErrValidation  = errors.New("validation error")
	ErrForbidden   = errors.New("forbidden")
	ErrConflict    = errors.New("Email sudah terdaftar")
	ErrUnavailable = errors.New("layanan autentikasi sedang bermasalah")
)

const DeletedUserName = "Akun dihapus"

var closedOrderStatuses = []string{
	repository.OrderCompleted, repository.OrderCancelled, repository.OrderExpired, repository.OrderRefunded,
}

// Aturan peran di /users (dipanggil owner atau admin):
//   - admin hanya boleh melihat dan mengelola pembeli (role "user");
//   - owner boleh juga mengelola staf (admin, warehouse, cs);
//   - akun owner tidak pernah bisa dibuat/diubah/dihapus lewat endpoint ini
//     (owner pertama dibuat lewat `go run ./seed -admin`); owner boleh melihatnya.
func canManageRole(caller, role string) bool {
	if role == repository.RoleUser {
		return caller == repository.RoleOwner || caller == repository.RoleAdmin
	}
	return caller == repository.RoleOwner && role != repository.RoleOwner && slices.Contains(repository.StaffRoles, role)
}

func canViewRole(caller, role string) bool {
	return caller == repository.RoleOwner || canManageRole(caller, role)
}

func knownRole(role string) bool {
	return role == repository.RoleUser || slices.Contains(repository.StaffRoles, role)
}

func checkRole(caller, role string) error {
	if !knownRole(role) {
		return fmt.Errorf("%w: role %q tidak dikenal", ErrValidation, role)
	}
	if !canManageRole(caller, role) {
		return fmt.Errorf("%w: role %s tidak boleh mengelola akun ber-role %s", ErrForbidden, caller, role)
	}
	return nil
}

func listRoles(caller, raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		if caller == repository.RoleOwner {
			return append([]string{repository.RoleUser}, repository.StaffRoles...), nil
		}
		return []string{repository.RoleUser}, nil
	}
	var roles []string
	for part := range strings.SplitSeq(raw, ",") {
		role := strings.TrimSpace(part)
		if !knownRole(role) {
			return nil, fmt.Errorf("%w: role %q tidak dikenal", ErrValidation, role)
		}
		if !canViewRole(caller, role) {
			return nil, fmt.Errorf("%w: role %s tidak boleh melihat akun ber-role %s", ErrForbidden, caller, role)
		}
		roles = append(roles, role)
	}
	return roles, nil
}

func hashPassword(password string) (string, error) {
	hashed, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("%w: kata sandi paling panjang 72 karakter", ErrValidation)
	}
	return string(hashed), nil
}

func isUniqueViolation(err error) bool {
	s := err.Error()
	return strings.Contains(s, "23505") || strings.Contains(s, "duplicate key")
}

func CreateUser(callerRole string, input *models.UserDTORequest) (*models.UserDTOResponse, error) {
	input.Name = strings.TrimSpace(input.Name)
	if err := validate.Struct(input); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrValidation, err)
	}
	hash, err := hashPassword(input.Password)
	if err != nil {
		return nil, err
	}
	role := input.Role
	if role == "" {
		role = repository.RoleUser
	}
	if err := checkRole(callerRole, role); err != nil {
		return nil, err
	}
	newUser := repository.User{
		Name:         input.Name,
		Email:        repository.NormalizeEmail(input.Email),
		PasswordHash: &hash,
		Role:         role,
		PictureURL:   optionalString(input.Picture),
		Provider:     repository.ProviderLocal,
	}

	if err := config.DB.Create(&newUser).Error; err != nil {
		if isUniqueViolation(err) {
			return nil, ErrConflict
		}
		return nil, err
	}
	resp := toUserResponse(userRow{User: newUser})
	return &resp, nil
}

type userRow struct {
	repository.User
	OrderCount     int64
	OpenOrderCount int64
}

func userRows() *gorm.DB {
	return config.DB.Model(&repository.User{}).Select(`users.*,
		(SELECT count(*) FROM orders WHERE orders.user_id = users.id AND orders.deleted_at IS NULL) AS order_count,
		(SELECT count(*) FROM orders WHERE orders.user_id = users.id AND orders.deleted_at IS NULL
			AND orders.status NOT IN ?) AS open_order_count`, closedOrderStatuses)
}

func ListUsers(callerRole string, query models.UserQuery) ([]models.UserDTOResponse, error) {
	roles, err := listRoles(callerRole, query.Role)
	if err != nil {
		return nil, err
	}
	limit := query.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	q := userRows().Where("users.role IN ?", roles)
	if term := strings.TrimSpace(query.Q); term != "" {
		like := "%" + strings.ToLower(term) + "%"
		q = q.Where("lower(users.name) LIKE ? OR lower(users.email) LIKE ?", like, like)
	}
	var rows []userRow
	if err := q.Order("users.id DESC").Limit(limit).Offset(max(query.Offset, 0)).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("failed to retrieve users: %v", err)
	}
	userResponses := make([]models.UserDTOResponse, 0, len(rows))
	for _, row := range rows {
		userResponses = append(userResponses, toUserResponse(row))
	}
	return userResponses, nil
}

func GetUserById(callerRole, id string) (*models.UserDTOResponse, error) {
	user, err := findUser(id)
	if err != nil {
		return nil, err
	}
	if !canViewRole(callerRole, user.Role) {
		return nil, fmt.Errorf("%w: role %s tidak boleh melihat akun ber-role %s", ErrForbidden, callerRole, user.Role)
	}
	return loadUser(user.ID)
}

func loadUser(id uint) (*models.UserDTOResponse, error) {
	var row userRow
	if err := userRows().First(&row, id).Error; err != nil {
		return nil, fmt.Errorf("failed to reload user: %v", err)
	}
	resp := toUserResponse(row)
	return &resp, nil
}

func UpdateUser(callerRole, id string, request *models.UserDTORequest) (*models.UserDTOResponse, error) {
	request.Name = strings.TrimSpace(request.Name)
	if err := validate.Struct(request); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrValidation, err)
	}
	user, err := findUser(id)
	if err != nil {
		return nil, err
	}
	// Akun yang diubah harus boleh dikelola pemanggil, begitu juga role barunya.
	if err := checkRole(callerRole, user.Role); err != nil {
		return nil, err
	}
	if request.Role != "" {
		if err := checkRole(callerRole, request.Role); err != nil {
			return nil, err
		}
	}
	hash, err := hashPassword(request.Password)
	if err != nil {
		return nil, err
	}
	updates := map[string]any{
		"name":          request.Name,
		"email":         repository.NormalizeEmail(request.Email),
		"password_hash": hash,
		"picture_url":   optionalString(request.Picture),
	}
	if request.Role != "" {
		updates["role"] = request.Role
	}
	passwordChanged := user.PasswordHash == nil ||
		bcrypt.CompareHashAndPassword([]byte(*user.PasswordHash), []byte(request.Password)) != nil
	err = config.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(user).Updates(updates).Error; err != nil {
			if isUniqueViolation(err) {
				return ErrConflict
			}
			return fmt.Errorf("failed to update user: %v", err)
		}
		if !passwordChanged {
			return nil
		}
		return revokeTokens(user.ID, time.Second)
	})
	if err != nil {
		return nil, err
	}
	return loadUser(user.ID)
}

func SetPassword(callerRole, id string, request *models.PasswordRequest) error {
	if err := validate.Struct(request); err != nil {
		return fmt.Errorf("%w: kata sandi 8 sampai 72 karakter", ErrValidation)
	}
	user, err := findUser(id)
	if err != nil {
		return err
	}
	if err := checkRole(callerRole, user.Role); err != nil {
		return err
	}
	if user.Provider != repository.ProviderLocal {
		return fmt.Errorf("%w: akun ini masuk dengan Google dan tidak memakai kata sandi", ErrValidation)
	}
	hash, err := hashPassword(request.Password)
	if err != nil {
		return err
	}
	return config.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(user).Update("password_hash", hash).Error; err != nil {
			return fmt.Errorf("failed to update password: %v", err)
		}
		return revokeTokens(user.ID, time.Second)
	})
}

func DeleteUser(callerRole, id string) error {
	user, err := findUser(id)
	if err != nil {
		return err
	}
	if err := checkRole(callerRole, user.Role); err != nil {
		return err
	}
	return config.DB.Transaction(func(tx *gorm.DB) error {
		closed := map[string]any{"deleted_at": time.Now()}
		if user.Role == repository.RoleUser {
			closed["name"] = DeletedUserName
			closed["email"] = ""
			closed["phone"] = nil
			closed["picture_url"] = nil
			closed["provider_sub"] = nil
			if user.PasswordHash != nil {
				closed["password_hash"] = "-"
			}
			if err := tx.Unscoped().Where("user_id = ?", user.ID).Delete(&repository.Cart{}).Error; err != nil {
				return fmt.Errorf("failed to delete cart: %v", err)
			}
		}
		if err := tx.Model(user).Updates(closed).Error; err != nil {
			return fmt.Errorf("failed to delete user: %v", err)
		}
		return revokeTokens(user.ID, time.Minute)
	})
}

func revokeTokens(userID uint, margin time.Duration) error {
	if err := utils.RevokeUserTokens(userID, time.Now().Add(margin), margin+jwt.RefreshTTL); err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return nil
}

// findUser memvalidasi id sebagai angka dulu supaya string dari URL tidak
// pernah masuk ke query sebagai SQL mentah.
func findUser(id string) (*repository.User, error) {
	uid, err := strconv.ParseUint(id, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("user %s: %w", id, ErrNotFound)
	}
	var user repository.User
	if err := config.DB.First(&user, uid).Error; err != nil {
		return nil, fmt.Errorf("user %s: %w", id, ErrNotFound)
	}
	return &user, nil
}

func toUserResponse(row userRow) models.UserDTOResponse {
	picture := ""
	if row.PictureURL != nil {
		picture = *row.PictureURL
	}
	return models.UserDTOResponse{
		ID:             row.ID,
		Name:           row.Name,
		Email:          row.Email,
		Role:           row.Role,
		Picture:        picture,
		Provider:       row.Provider,
		Sub:            row.ProviderSub,
		CreatedAt:      row.CreatedAt,
		OrderCount:     row.OrderCount,
		OpenOrderCount: row.OpenOrderCount,
	}
}

func optionalString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
