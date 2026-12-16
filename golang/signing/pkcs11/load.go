package pkcs11

import "sync"

// loader keeps every module this process loaded, by path. A PKCS#11 module is process-wide state in C: it is
// initialized once (a second C_Initialize answers CKR_CRYPTOKI_ALREADY_INITIALIZED) and its login state is shared
// by every session of the process on a token. So a module is loaded and initialized at the first Open of its path
// and kept for the life of the process, as SunPKCS11 keeps its providers, and never finalized: a C_Finalize by one
// Token would end the sessions of every other. This is the package's one piece of shared state, and it mirrors
// what the module itself already shares; tokens, sessions and keys stay per Open.
type loader struct {
	mu      sync.Mutex
	modules map[string]*native
	load    func(path string) (*native, error)
}

var modules = &loader{load: loadNative}

func (l *loader) get(path string) (*native, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if module, ok := l.modules[path]; ok {
		return module, nil
	}
	module, err := l.load(path)
	if err != nil {
		return nil, err
	}
	if err := module.initialize(); err != nil {
		return nil, err
	}
	if l.modules == nil {
		l.modules = map[string]*native{}
	}
	l.modules[path] = module
	return module, nil
}
