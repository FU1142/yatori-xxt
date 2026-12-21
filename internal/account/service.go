package account

import (
	"errors"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const SupportedPlatform = "XUEXITONG"

var ErrLearningSessionChanged = errors.New("学习通账号会话已更新，请重试")

type Service struct {
	db *gorm.DB
}

func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

type EnsureLearningAccountInput struct {
	LoginAccount   string
	Password       *string
	PlatformUserID string
	Name           string
	AvatarURL      string
	SchoolName     string
	Cookies        []*http.Cookie
}

func (s *Service) EnsureLearningAccountWithSession(input EnsureLearningAccountInput) (model.AccountPO, error) {
	var accountPO model.AccountPO
	loginAccount := strings.TrimSpace(input.LoginAccount)
	platformUserID := strings.TrimSpace(input.PlatformUserID)
	err := s.db.Transaction(func(tx *gorm.DB) error {
		matchedByPlatform := false
		if platformUserID != "" {
			err := tx.Where("account_type = ? AND platform_user_id = ?", SupportedPlatform, platformUserID).First(&accountPO).Error
			if err == nil {
				matchedByPlatform = true
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}

		if !matchedByPlatform {
			err := tx.Where("account_type = ? AND account = ?", SupportedPlatform, loginAccount).First(&accountPO).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				id, newIDErr := uuid.NewV7()
				if newIDErr != nil {
					return newIDErr
				}
				accountPO = model.AccountPO{ID: id.String(), AccountType: SupportedPlatform, Account: loginAccount}
				if err := tx.Create(&accountPO).Error; err != nil {
					return err
				}
			}
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}

		updates := map[string]any{}
		if input.Password != nil && accountPO.Password != *input.Password {
			accountPO.Password = *input.Password
			updates["password"] = accountPO.Password
		}
		if platformUserID != "" && accountPO.PlatformUserID != platformUserID {
			updates["platform_user_id"] = platformUserID
			accountPO.PlatformUserID = platformUserID
		}
		if input.Cookies != nil {
			now := time.Now()
			if accountPO.SessionUpdatedAt != nil && !now.After(*accountPO.SessionUpdatedAt) {
				now = accountPO.SessionUpdatedAt.Add(time.Nanosecond)
			}
			if err := replaceCookies(tx, accountPO.ID, input.Cookies); err != nil {
				return err
			}
			updates["session_updated_at"] = &now

			accountPO.SessionUpdatedAt = &now
		}
		if input.Name != "" && accountPO.Name != input.Name {
			updates["name"] = input.Name
			accountPO.Name = input.Name
		}
		if input.AvatarURL != "" && accountPO.AvatarURL != input.AvatarURL {
			updates["avatar_url"] = input.AvatarURL
			accountPO.AvatarURL = input.AvatarURL
		}
		if input.SchoolName != "" && accountPO.SchoolName != input.SchoolName {
			updates["school_name"] = input.SchoolName
			accountPO.SchoolName = input.SchoolName
		}
		if len(updates) > 0 {
			if updateErr := tx.Model(&accountPO).Updates(updates).Error; updateErr != nil {
				return updateErr
			}
		}
		return nil
	})
	return accountPO, err
}

func (s *Service) LoadLearningSession(accountID string) (model.AccountPO, []*http.Cookie, error) {
	var accountPO model.AccountPO
	var cookies []*http.Cookie
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&accountPO, "id = ?", accountID).Error; err != nil {
			return err
		}
		var rows []model.CookiePO
		if err := tx.Where("account_id = ?", accountID).Order("position").Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			cookies = append(cookies, &http.Cookie{Name: r.Name, Value: r.Value, Path: r.Path, Domain: r.Domain, Expires: r.Expires, MaxAge: r.MaxAge, Secure: r.Secure, HttpOnly: r.HTTPOnly, SameSite: r.SameSite})
		}
		return nil
	})
	return accountPO, cookies, err
}

func replaceCookies(tx *gorm.DB, id string, cookies []*http.Cookie) error {
	if err := tx.Where("account_id = ?", id).Delete(&model.CookiePO{}).Error; err != nil {
		return err
	}
	rows := make([]model.CookiePO, 0, len(cookies))
	for i, c := range cookies {
		if c == nil || strings.TrimSpace(c.Name) == "" {
			return errors.New("账号会话缺少 Cookie 名称")
		}
		rows = append(rows, model.CookiePO{AccountID: id, Position: i, Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path, Expires: c.Expires, MaxAge: c.MaxAge, Secure: c.Secure, HTTPOnly: c.HttpOnly, SameSite: c.SameSite})
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.Create(&rows).Error
}

func (s *Service) UpdateLearningSession(accountID string, cookies []*http.Cookie, platformUserID string, expectedUpdatedAt *time.Time) error {
	updatedAt := time.Now()
	if expectedUpdatedAt != nil && !updatedAt.After(*expectedUpdatedAt) {
		updatedAt = expectedUpdatedAt.Add(time.Nanosecond)
	}
	updates := map[string]any{"session_updated_at": updatedAt}
	if strings.TrimSpace(platformUserID) != "" {
		updates["platform_user_id"] = strings.TrimSpace(platformUserID)
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		query := tx.Model(&model.AccountPO{}).Where("id = ?", accountID)
		if expectedUpdatedAt == nil {
			query = query.Where("session_updated_at IS NULL")
		} else {
			query = query.Where("session_updated_at = ?", *expectedUpdatedAt)
		}
		result := query.Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrLearningSessionChanged
		}
		return replaceCookies(tx, accountID, cookies)
	})
}
