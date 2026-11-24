// Command pingbox sends ICMP echo requests to each host and shows the results in the terminal.
package main

import "os"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
