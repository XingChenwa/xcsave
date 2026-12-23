# Third-party dependencies

`DEPENDENCIES.json` records packages from the npm lockfile and Go checksum file, and relative paths to available license and notice copies. No dependency source or binaries are bundled here. npm and Go retrieve dependencies during a build. Optional packages for other platforms may not have been installed on the validation host; their license identifiers are retained from the lockfile. Refer to the package itself for complete notices when distributing a new binary.
