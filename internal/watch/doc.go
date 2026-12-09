// Package watch snapshots the modification state of the router file and its
// transitive import tree. The server uses the snapshot to detect an edit and
// rebuild its VM pool (hot reload).
//
// The package polls with os.Stat, not an OS notification API. A notifier needs
// a watch for each directory and a watcher goroutine with a shutdown lifecycle.
// It also behaves differently on each platform. A stat for each file costs
// nothing that the request rate of a mock would notice.
package watch
