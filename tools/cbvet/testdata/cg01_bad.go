package fixture

import (
	"os"      // want CG01
	"reflect" // want CG01
	"sync"    // want CG01
	"time"    // want CG01
	"unsafe"  // want CG01
)

var _ = os.Args
var _ reflect.Kind
var _ sync.Mutex
var _ time.Duration
var _ unsafe.Pointer
