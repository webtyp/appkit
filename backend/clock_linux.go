package backend

import "syscall"

// timeError is adjtimex's answer when no time source keeps the clock in step (TIME_ERROR).
const timeError = 5

func init() { clockUnsynced = kernelSaysUnsynced }

// kernelSaysUnsynced asks the kernel (adjtimex, read only) whether a time source keeps the clock in step.
func kernelSaysUnsynced() bool {
	var tx syscall.Timex
	state, err := syscall.Adjtimex(&tx)
	return err == nil && state == timeError
}
