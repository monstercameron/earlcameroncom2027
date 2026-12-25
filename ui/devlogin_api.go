//go:build fwdev && !production

package ui

import "github.com/monstercameron/GoWebFrameWerks/rpc"

// AdminDevSignIn starts a real editor session without credentials in local
// development builds. It is triple-locked:
//  1. Compile-time isolation: declared and handled only with fwdev && !production.
//  2. Runtime guard: server rejects non-loopback or externally proxied requests (403).
//  3. Real session + audit log: inserts a genuine DB session via blog.Store.DevSession,
//     records it in sign_ins, and logs a WARN ("dev login bypass used").
var AdminDevSignIn = rpc.Action[struct{}, AdminStatus](API, "admin.devSignIn")
