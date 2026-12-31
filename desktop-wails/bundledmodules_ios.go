package main

import "io/fs"

// Historical WASI archives remain in the repository for migration evidence;
// the mobile application embeds only its compiled native modules and data.
func bundledModuleSource() fs.FS { return nil }
