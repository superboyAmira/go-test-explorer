package bad

// bad does not compile on purpose: it is the fixture for the build-failure
// path of a test run. `go test` reports it as a package that failed to build
// (test2json "build-output" lines plus a package-level "fail" with
// FailedBuild set).
var x = notdefined
