package backend

import (
	"webtyp.com/events"
	"webtyp.com/notify"
	notifybackend "webtyp.com/notify/backend"
)

func attachCriticalFileLog(broker events.Broker, logger func(...any)) error {
	fl := notifybackend.NewCriticalFileLog(notifybackend.DefaultCriticalLogFile)
	_, err := notify.Subscribe(broker, func(a notify.Alert) {
		if werr := fl.WriteAlert(a); werr != nil && logger != nil {
			logger(werr)
		}
	}, func(err error) {
		if logger != nil {
			logger(err)
		}
	})
	return err
}
