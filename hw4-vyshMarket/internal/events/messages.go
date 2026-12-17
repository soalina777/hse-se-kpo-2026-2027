package events

const Requests = "vyshmarket.payment.requested"
const Results = "vyshmarket.payment.completed"

const (
	New       = "NEW"
	Finished  = "FINISHED"
	Cancelled = "CANCELLED"
)

type Request struct {
	OrderID string `json:"order_id"`
	UserID  string `json:"user_id"`
	Amount  int64  `json:"amount"`
}

type Result struct {
	OrderID string `json:"order_id"`
	Status  string `json:"status"`
}

func ValidOrderID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for _, char := range id {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}
	return true
}
