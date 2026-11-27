# Running the distributed Game of Life

## Local machine

Open one terminal per process from the repository root.

```bash
go run ./worker-server -listen 127.0.0.1:8040
go run ./worker-server -listen 127.0.0.1:8041
go run ./worker-server -listen 127.0.0.1:8042
go run ./engine-server -listen 127.0.0.1:8030 -workers 127.0.0.1:8040,127.0.0.1:8041,127.0.0.1:8042
GOL_BROKER_ADDR=127.0.0.1:8030 go test ./tests -count=1 -run 'TestGol|TestAlive|TestPgm|TestKeyboard' -race
```

Run the normal controller with (the SDL window is needed for the s, p, q and k keys;
add `-headless` to run without a window):

```bash
GOL_BROKER_ADDR=127.0.0.1:8030 go run . -w 512 -h 512 -t 8
```

## AWS EC2

Assume the broker has private IP `10.0.1.10` and three workers have private IPs
`10.0.1.21`, `10.0.1.22`, and `10.0.1.23`.

On each worker instance:

```bash
go run ./worker-server -listen 0.0.0.0:8040
```

On the broker instance:

```bash
go run ./engine-server -listen 0.0.0.0:8030 -workers 10.0.1.21:8040,10.0.1.22:8040,10.0.1.23:8040
```

On the controller machine, use the broker's reachable address. If the controller is
outside the VPC this is normally the broker's public IP or DNS name:

```bash
GOL_BROKER_ADDR=BROKER_PUBLIC_IP:8030 go run . -w 512 -h 512 -t 8
```

Security groups should allow TCP 8040 from the broker security group to the worker
security group, and TCP 8030 from the controller's public IP to the broker security
group. Do not expose worker port 8040 to the public internet.
