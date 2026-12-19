package fsstore

// Windows FlushFileBuffers requires write access, which os.Open on a
// directory cannot provide. File contents are still synced before close.
func syncDir(string) error { return nil }
