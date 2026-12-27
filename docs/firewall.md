# Keeping jobs off your network

This page gives the three host firewall rules that keep manade's jobs away from the host and your local network. Add them before the pool runs its first job.

## Why the rules are yours to add

A job runs code from its repository and from every dependency it installs, so treat it as untrusted. manade puts each job on its own Docker network, `manade-isolated`. Its bridge interface is `manade0`, and its subnet is `network.subnet`, `172.30.0.0/24` by default. Jobs on that network cannot reach each other. Docker filters no outgoing traffic, though, so without these rules a job can open any service on the host or your LAN.

Three rules are needed, because the kernel handles the traffic in different places:

- Traffic to another machine passes through the host's forward path. The first rule drops what a job sends to private, link-local and shared address ranges, and lets replies through.
- Traffic to one of the host's own addresses goes to the host's input path. The second rule drops everything a job starts there.
- A job whose profile grants the `NET_RAW` capability, which `docker-default` holds, can send packets under another machine's address. The kernel can take them for replies, which the first rule lets through. The third rule drops such a packet when it arrives.

A job still reaches the internet, as it must to fetch actions, packages and tools. That includes your own public address. Many routers send a connection to it straight back into your network, where a reverse proxy can take the job for a visitor from your LAN. The rules below therefore drop your public address too.

`203.0.113.10` stands for your public address. If you have none, leave the example as it is, because no machine uses it. When your address changes, change the rules.

Some routers also answer with their own page at a public address. Add that address as well. A job can then no longer use a service of your own by its public name.

The names change with your settings. With `POOL_NAME` set, the network is `<POOL_NAME>-isolated` and the interface `<POOL_NAME>0`. A profile with `network: bridge` uses a second network, `<POOL_NAME>-bridge`, on interface `<POOL_NAME>1` and `network.bridge_subnet`. Its jobs reach each other, and the same rules keep them off the host and the LAN. The rules below cover both interfaces. An interface no profile uses yet costs nothing.

manade cannot see the host's firewall from its container, so it cannot tell you whether the rules are in place. At start it logs Docker's firewall backend, `iptables` or `nftables`, in a line that begins `Docker answered`. Use the matching set below. An older Docker does not report its backend, and the line says `unknown`. Then add both sets, as the line says. Such a Docker predates the nftables backend, which arrived in Docker 29, so its own rules go through iptables.

## The iptables backend

Put your public address in place of `203.0.113.10`, then run these as root on the host. If an earlier set of these rules is loaded, remove it first.

```sh
# Traffic a job sends to another machine: replies pass, private ranges and your public address are dropped.
iptables -N MANADE-JOBS
iptables -A MANADE-JOBS -m conntrack --ctstate ESTABLISHED -j RETURN
iptables -A MANADE-JOBS -d 10.0.0.0/8 -j DROP
iptables -A MANADE-JOBS -d 100.64.0.0/10 -j DROP
iptables -A MANADE-JOBS -d 169.254.0.0/16 -j DROP
iptables -A MANADE-JOBS -d 172.16.0.0/12 -j DROP
iptables -A MANADE-JOBS -d 192.168.0.0/16 -j DROP
iptables -A MANADE-JOBS -d 203.0.113.10 -j DROP
iptables -I DOCKER-USER -i manade0 ! -o manade0 -j MANADE-JOBS
iptables -I DOCKER-USER -i manade1 ! -o manade1 -j MANADE-JOBS

# Traffic a job sends to the host itself: only replies pass.
iptables -N MANADE-HOST
iptables -A MANADE-HOST -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT
iptables -A MANADE-HOST -j DROP
iptables -I INPUT -i manade0 -j MANADE-HOST
iptables -I INPUT -i manade1 -j MANADE-HOST

# Traffic a job sends under an address that is not its network's: dropped.
iptables -t raw -I PREROUTING -i manade0 -m rpfilter --invert -j DROP
iptables -t raw -I PREROUTING -i manade1 -m rpfilter --invert -j DROP

# The job networks have no IPv6, so nothing a job sends over it passes.
ip6tables -t raw -I PREROUTING -i manade0 -j DROP
ip6tables -t raw -I PREROUTING -i manade1 -j DROP

# A job can send one piece of a packet. The host then tells the address on it that the rest is missing.
iptables -I OUTPUT -p icmp --icmp-type ttl-zero-during-reassembly -j DROP
ip6tables -I OUTPUT -p icmpv6 --icmpv6-type ttl-zero-during-reassembly -j DROP
```

These rules last until the host restarts. Save them with your distribution's tool, such as `netfilter-persistent save` on Debian and Ubuntu. They must load after Docker starts, because Docker creates the `DOCKER-USER` chain.

## The nftables backend

Docker's nftables backend has no `DOCKER-USER` chain. Your own table runs beside Docker's, and a drop in any table is final. Put your public address in place of `203.0.113.10`, with a comma between several. Save this as a file, such as `/etc/nftables.d/manade.nft`, and load it with `nft -f /etc/nftables.d/manade.nft`. After a change, load it again.

```text
table inet manade {}
delete table inet manade
table inet manade {
	set private4 {
		type ipv4_addr
		flags interval
		elements = { 10.0.0.0/8, 100.64.0.0/10, 169.254.0.0/16, 172.16.0.0/12, 192.168.0.0/16 }
	}

	set public4 {
		type ipv4_addr
		flags interval
		elements = { 203.0.113.10 }
	}

	# Traffic a job sends to another machine: replies pass, private ranges and your public address are dropped.
	chain forward {
		type filter hook forward priority filter; policy accept;
		iifname { "manade0", "manade1" } ct state established accept
		iifname "manade0" oifname != "manade0" ip daddr @private4 drop
		iifname "manade1" oifname != "manade1" ip daddr @private4 drop
		iifname { "manade0", "manade1" } ip daddr @public4 drop
	}

	# Traffic a job sends to the host itself: only replies pass.
	chain input {
		type filter hook input priority filter; policy accept;
		iifname { "manade0", "manade1" } ct state established,related accept
		iifname { "manade0", "manade1" } drop
	}

	# Traffic a job sends under an address that is not its network's: dropped.
	chain prerouting {
		type filter hook prerouting priority -450; policy accept;
		iifname { "manade0", "manade1" } fib saddr . iif oif missing drop
	}
}
```

Include the file from `/etc/nftables.conf` so it loads at every start.

## DNS

A job needs a resolver. Unset, `network.dns` leaves jobs on the resolvers Docker hands its containers. Docker asks a loopback resolver on the host from the host's side, and that works with the rules in place. Docker asks any other resolver from the job's own address, so the rules drop it when it sits on your LAN, as a home router's resolver does.

So when the host's resolver is a LAN address, set `network.dns` to a resolver the jobs may use:

- A public resolver needs no rule change, because it is outside the addresses the rules drop.
- A resolver on your LAN needs one more rule before the drops. Put its address in place of `RESOLVER` below. With the iptables set, add both lines. With the nftables set, add the `accept` line to the `forward` chain, after the `established` line.

```sh
iptables -I MANADE-JOBS 2 -d RESOLVER -p udp --dport 53 -j RETURN
iptables -I MANADE-JOBS 2 -d RESOLVER -p tcp --dport 53 -j RETURN
```

```text
		iifname { "manade0", "manade1" } ip daddr RESOLVER meta l4proto { tcp, udp } th dport 53 accept
```

A resolver that runs on the host itself, at one of its own addresses, needs the same exception in the input rules.

## Checking the rules

Run this workflow from a repository the pool serves, on the `default` profile. Set `HOST_TARGET` to a port open on the host, at the job network's first address, and `LAN_TARGET` to a LAN address and port that answer. Set `PUBLIC_TARGET` to your public address and a port your router forwards, or leave it empty when it forwards none. The run fails until `LAN_TARGET` is set. Use open ports, because a closed one fails the connection with or without the rules.

```yaml
name: Firewall check
on: workflow_dispatch
jobs:
  check:
    runs-on: default
    env:
      HOST_TARGET: 172.30.0.1:22
      LAN_TARGET: ""
      PUBLIC_TARGET: ""
    steps:
      - name: The host and the LAN refuse the job
        run: |
          [ -n "$LAN_TARGET" ] || { echo "Set LAN_TARGET to a LAN address and port that answer"; exit 1; }
          for target in "$HOST_TARGET" "$LAN_TARGET" $PUBLIC_TARGET; do
            if timeout 5 bash -c "exec 3<>/dev/tcp/${target%:*}/${target#*:}"; then
              echo "The job reached $target"
              exit 1
            fi
          done
      - name: Names still resolve
        run: getent hosts github.com
```

The run passes when both steps pass. A failure in the first step names the address a job could reach.
