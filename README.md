# pingbox

**pingbox** pings one or more hosts frequently and shows latency and loss in the
terminal. IPv4 only. macOS and Linux.

![pingbox pings 8.8.8.8, triolan.ua and a LAN router](docs/demo.gif)

Each host has one band: raw samples on the right, one box plot per minute on
the left, and loss on a separate row. The Y scale is logarithmic. All data
stays in memory: minutes for the last week and all hours since the start. Hour
and minute history views let you scroll back through the run.

## Why pingbox

- One sample is one Braille dot column, not resampled to the screen width.
- A new sample moves the graph one column. Old columns and the scale do not change.
- Box plots per minute and per hour show a long run on one screen.

## Install with Go

```sh
go install github.com/serguacom/pingbox@latest
pingbox 1.1.1.1 8.8.8.8 example.com
```

## Run with Docker

```sh
docker run --rm -it serguacom/pingbox:latest 1.1.1.1 8.8.8.8
```

The image is available for `linux/amd64` and `linux/arm64`. Docker Desktop adds
the latency of its virtual network to the results. On macOS, use the Go install.

## Usage

Flags come before hosts. Durations use the Go syntax: `200ms`, `1s`, `500us`.

| Flag        | Default | Meaning                                                        |
|-------------|---------|----------------------------------------------------------------|
| `-i`        | `200ms` | Interval between requests, `10ms` or more                      |
| `--timeout` | `1s`    | Reply deadline and top of the scale, `10s` or less             |
| `--min`     | `1ms`   | Bottom of the scale, `1us` or more; use `100us` on a wired LAN |

## Keys

| Key           | Action                                                               |
|---------------|----------------------------------------------------------------------|
| `Tab`         | Go to the next view: live, hour history, minute history              |
| `Left, Right` | History view: move by 1 hour or 1 minute                             |
| `PgUp, PgDn`  | History view: move by 1 week or 1 hour                               |
| `Home, End`   | History view: go to the oldest or newest time                        |
| `q, Esc`      | History view: go to the live view. Live view: stop the program       |
| `Ctrl-C`      | Stop the program                                                     |
| `Shift`       | Hold it with `PgUp`, `PgDn`, `Home` or `End` if the terminal scrolls |

## Exit codes

`0` = stopped by a key or a signal (pingbox prints a summary for each host),
`1` = runtime error, `2` = usage error.

## License

[BSD 2-Clause](LICENSE).
