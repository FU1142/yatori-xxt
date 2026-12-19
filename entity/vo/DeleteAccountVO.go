package vo

type DeleteAccountRequest struct {
	Uid         string `json:"uid"`
	AccountType string `json:"accountType"`

	Account  string `json:"account"`
	Password string `json:"password"`
}
