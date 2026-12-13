package supervisor

// hardMemoryLimitMB is the OS-enforced cap for a server whose configured memory is memoryMB.
// Game servers (notably the JVM with -Xmx = memoryMB) need headroom for native memory,
// so the hard limit is memoryMB + 25% (at least 256 MB).
func hardMemoryLimitMB(memoryMB int) int {
	extra := memoryMB / 4
	if extra < 256 {
		extra = 256
	}
	return memoryMB + extra
}
