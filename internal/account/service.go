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
				password := ""
				if input.Password != nil {
					password = *input.Password
				}
				accountPO = model.AccountPO{
					ID: id.String(), AccountType: SupportedPlatform,
					Account: loginAccount, Password: password,
					PlatformUserID: platformUserID, Name: input.Name,
					AvatarURL: input.AvatarURL, SchoolName: input.SchoolName, CoursesCustomJSON: "{}",
				}
				if input.Cookies != nil {
					cookies, encodeErr := encodeCookies(input.Cookies)
					if encodeErr != nil {
						return encodeErr
					}
					now := time.Now()
					accountPO.SessionCookies = cookies
					accountPO.SessionUpdatedAt = &now
				}
				return tx.Create(&accountPO).Error
			}
			if err != nil {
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
			cookies, encodeErr := encodeCookies(input.Cookies)
			if encodeErr != nil {
				return encodeErr
			}
			now := time.Now()
			if accountPO.SessionUpdatedAt != nil && !now.After(*accountPO.SessionUpdatedAt) {
				now = accountPO.SessionUpdatedAt.Add(time.Nanosecond)
			}
			updates["session_cookies"] = cookies
			updates["session_updated_at"] = &now
			accountPO.SessionCookies = cookies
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
	if err := s.db.Where("id = ?", accountID).First(&accountPO).Error; err != nil {
		return model.AccountPO{}, nil, err
	}
	cookies, err := decodeCookies(accountPO.SessionCookies)
	if err != nil {
		return model.AccountPO{}, nil, err
	}
	accountPO.SessionCookies = ""
	return accountPO, cookies, nil
}

func (s *Service) UpdateLearningSession(accountID string, cookies []*http.Cookie, platformUserID string, expectedUpdatedAt *time.Time) error {
	sessionCookies, err := encodeCookies(cookies)
	if err != nil {
		return err
	}
	updatedAt := time.Now()
	if expectedUpdatedAt != nil && !updatedAt.After(*expectedUpdatedAt) {
		updatedAt = expectedUpdatedAt.Add(time.Nanosecond)
	}
	updates := map[string]any{"session_cookies": sessionCookies, "session_updated_at": updatedAt}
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
		return nil
	})
}
