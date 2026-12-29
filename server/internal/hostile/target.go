package hostile

import (
	"errors"
	"fmt"
	"net/netip"
)

// ErrTarget reports an address that must not be attacked.
var ErrTarget = errors.New("only a server on this computer may be attacked")

// CheckTarget returns ErrTarget unless an address is a loopback address with a port, such as 127.0.0.1:8080. It takes no
// names, because what one stands for can change between the check and the attack.
func CheckTarget(address string) error {
	target, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrTarget, err)
	}
	if !target.Addr().Unmap().IsLoopback() {
		return fmt.Errorf("%w: %s", ErrTarget, address)
	}
	return nil
}
