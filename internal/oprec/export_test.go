package oprec

// SetPauseObserver ставит наблюдатель паузы итога; возвращает функцию, которая его снимает.
func SetPauseObserver(f func()) (restore func()) {
	prev := pauseObserver
	pauseObserver = f
	return func() { pauseObserver = prev }
}

// FinishHistory — finishHistory для тестов стопки по автору.
func FinishHistory(history History, op Op) (History, error) { return finishHistory(history, op) }
