package executor

import (
	"encoding/binary"
	"errors"
	"net/netip"
	"strconv"

	"github.com/cplieger/manade/internal/docker"
	"github.com/cplieger/manade/internal/wall"
)

// Each job gets a network of 8 addresses: one for its bridge, one for itself.
const jobBits = 29

var errNoSubnet = errors.New("no address is left for another job")

// nets hands out the networks of the jobs. The caller serialises.
type nets struct {
	taken map[int]bool
	pool  netip.Prefix
	next  int
}

func newNets(pool netip.Prefix) *nets { return &nets{pool: pool.Masked(), taken: map[int]bool{}} }

// take is the network of a new job. Numbers are used in turn, so that a network
// just given back is not the next one again.
func (n *nets) take(internet bool) (*docker.JobNetwork, int, error) {
	size := 0
	if n.pool.Addr().Is4() && n.pool.Bits() <= jobBits {
		size = 1 << (jobBits - n.pool.Bits())
	}
	for range size {
		i := n.next
		n.next = (n.next + 1) % size
		if n.taken[i] {
			continue
		}
		n.taken[i] = true
		base := n.pool.Addr().As4()
		binary.BigEndian.PutUint32(base[:], binary.BigEndian.Uint32(base[:])+uint32(i)<<(32-jobBits)) //nolint:gosec // G115: i is below size, which fits the pool
		name := wall.ShutPrefix
		if internet {
			name = wall.OpenPrefix
		}
		name += strconv.Itoa(i)
		return &docker.JobNetwork{Name: name, Bridge: name, Subnet: netip.PrefixFrom(netip.AddrFrom4(base), jobBits), Internal: !internet}, i, nil
	}
	return nil, 0, errNoSubnet
}

func (n *nets) give(i int) { delete(n.taken, i) }

// gateway is the executor's own address in a job's network.
func gateway(n *docker.JobNetwork) netip.Addr { return n.Subnet.Addr().Next() }
