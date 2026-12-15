// Package fstest provides selected capability conformance tests, assertions
// and fault seams. Factories own isolated resources and cleanup; passing the
// portable suite is not live-service qualification, containment,
// crash-durability or full protocol conformance. TCP proxy helpers start
// caller-owned listeners/worker goroutines.
//
// Run the shared contract against an adapter factory, then assert on stored
// objects in adapter-specific tests:
//
//	func TestAdapter(t *testing.T) {
//		fstest.TestFilesystem(t, func(t *testing.T) fstest.Filesystem {
//			return memory.New()
//		})
//	}
//
//	func TestPublishReport(t *testing.T) {
//		store := memory.New()
//		path := filesystem.MustParsePath("reports/daily.csv")
//		fstest.AssertMissing(t, store, path)
//		publishReport(t.Context(), store, path)
//		fstest.AssertExists(t, store, path)
//		fstest.AssertContents(t, store, path, []byte("day,total\n"))
//	}
//
// AssertContents reads at most one byte more than the expected contents, so
// an unexpectedly large object fails without being buffered in full.
package fstest
