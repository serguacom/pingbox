# pingbox

**pingbox** sends ICMP echo requests to one or more hosts at a short interval and
shows the results in the terminal. Each host gets one band: raw samples on the
right, one box plot per minute on the left, and loss apart from latency. The
Y scale is logarithmic and fixed for the whole run, so a frame never rescales.
All data stays in memory: minutes for the last week and all hours since the
start. Hour and minute history views let you scroll back through the run.

IPv4 only. macOS and Linux. No root.

![pingbox pings 8.8.8.8, triolan.ua and a LAN router](docs/demo.gif)

## Why pingbox

- One sample is one Braille dot column. pingbox does not resample the data
  to the screen width.
- A new sample moves the graph by one column. Old columns do not change, and
  the scale does not change.
- Older samples become one box plot per minute and per hour. You see a long
  run on one screen, not only the last samples.

## Install with Go

```sh
go install github.com/serguacom/pingbox@latest
```

Then run:

```sh
pingbox 1.1.1.1 8.8.8.8 example.com
```

On Linux, an unprivileged ICMP socket needs your group in the sysctl
`net.ipv4.ping_group_range`. Most distributions allow all groups already. If not:

```sh
sudo sysctl -w net.ipv4.ping_group_range="0 2147483647"
```

## Run with Docker

```sh
docker run --rm -it serguacom/pingbox:latest 1.1.1.1 8.8.8.8
```

Images are published for `linux/amd64` and `linux/arm64`. Docker Desktop on macOS
and Windows sends the packets through its own virtual network, which adds to the
measured latency. There, use the Go install.

## Usage

```text
pingbox [flags] host [host...]
```

Flags come before hosts. Durations use the Go syntax: `200ms`, `1s`, `500us`.

| Flag        | Default | Meaning                                                   |
|-------------|---------|-----------------------------------------------------------|
| `-i`        | `200ms` | Interval between requests, `10ms` or more                 |
| `--timeout` | `1s`    | Reply deadline and top of the scale, `10s` or less        |
| `--min`     | `1ms`   | Bottom of the scale, `1us` or more, less than `--timeout` |

On a wired LAN, use `--min 100us`.

## Keys

| Key           | Action                                                               |
|---------------|----------------------------------------------------------------------|
| `Tab`         | Go to the next view: live, hour history, minute history              |
| `Left, Right` | History view: move by 1 hour or 1 minute                             |
| `PgUp, PgDn`  | History view: move by 1 week of hours or 1 hour of minutes           |
| `Home, End`   | History view: go to the oldest or newest time                        |
| `q, Esc`      | History view: go to the live view. Live view: stop the program       |
| `Ctrl-C`      | Stop the program                                                     |
| `Shift`       | Hold it with `PgUp`, `PgDn`, `Home` or `End` if the terminal scrolls |

## Exit codes

On exit, pingbox prints a summary for each host.

`0` = stopped by a key or a signal, `1` = runtime error, `2` = usage error.

## License

BSD 2-Clause. See [LICENSE](LICENSE).
