//go:build !windows

package lanaccess

func RunHelper(args []string) (bool, int) {
	return len(args) > 0 && args[0] == "-lan-firewall-helper", 1
}
