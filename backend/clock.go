package backend

// msgClockUnsynced: every device takes its time from this server (D25), so its clock must be kept in step.
const msgClockUnsynced = "appkit: this server's clock is not kept in step by any time source — every device takes its time from it: turn time sync on (timedatectl set-ntp true)"

// clockUnsynced reports whether this machine says its clock is not kept in step; nil where the system cannot tell.
var clockUnsynced func() bool
