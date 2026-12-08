package oprec

// SetPauseObserver ставит наблюдатель паузы итога; возвращает функцию, которая его снимает.
func SetPauseObserver(f func()) (restore func()) {
	prev := pauseObserver
	pauseObserver = f
	return func() { pauseObserver = prev }
}
