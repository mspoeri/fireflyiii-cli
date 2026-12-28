// Package licenses holds the license texts that every copy of ff3 must contain.
package licenses

import "embed"

// License is the license of ff3, a copy of the file LICENSE in the root of the repository.
//
//go:embed LICENSE
var License string

// Notice names the copyright holder of ff3 and the work that ff3 is derived from.
//
//go:embed NOTICE
var Notice string

// ThirdParty holds the licenses and notices of the software that is compiled into ff3: third_party/<module path> for
// a module, third_party/go for the standard library and the runtime.
//
//go:embed third_party
var ThirdParty embed.FS
