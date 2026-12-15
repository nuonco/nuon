package permissions

import (
	"fmt"
)

type Set map[string]Permission

func NewSet() map[string]Permission {
	return make(map[string]Permission, 0)
}

func (p Set) Add(set map[string]*string) error {
	for k, v := range set {
		if k == APIPermissionKey {
			if v == nil || *v == "" {
				return fmt.Errorf("api permission requires a value")
			}
			if _, err := ParseAPI(*v); err != nil {
				return err
			}
			p[k] = Permission(*v)
			continue
		}

		perm, err := NewPermission(*v)
		if err != nil {
			return err
		}

		// Merging is additive across an account's roles, so keep the stronger
		// grant when the same object appears in multiple policies. Without this,
		// a read-only policy could clobber an "all" grant from another role
		// depending on iteration order.
		if existing, ok := p[k]; ok && existing == PermissionAll {
			continue
		}

		p[k] = perm
	}

	return nil
}
