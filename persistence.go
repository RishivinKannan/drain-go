// SPDX-License-Identifier: MIT

package drain3

import (
	"os"
)

// PersistenceHandler defines the interface for state persistence.
type PersistenceHandler interface {
	SaveState(state []byte) error
	LoadState() ([]byte, error)
}

// FilePersistence persists state to a file.
type FilePersistence struct {
	FilePath string
}

// NewFilePersistence creates a new FilePersistence.
func NewFilePersistence(filePath string) *FilePersistence {
	return &FilePersistence{FilePath: filePath}
}

func (f *FilePersistence) SaveState(state []byte) error {
	return os.WriteFile(f.FilePath, state, 0644)
}

func (f *FilePersistence) LoadState() ([]byte, error) {
	if _, err := os.Stat(f.FilePath); os.IsNotExist(err) {
		return nil, nil
	}
	return os.ReadFile(f.FilePath)
}

// MemoryBufferPersistence persists state in memory.
type MemoryBufferPersistence struct {
	state []byte
}

// NewMemoryBufferPersistence creates a new MemoryBufferPersistence.
func NewMemoryBufferPersistence() *MemoryBufferPersistence {
	return &MemoryBufferPersistence{}
}

func (m *MemoryBufferPersistence) SaveState(state []byte) error {
	m.state = make([]byte, len(state))
	copy(m.state, state)
	return nil
}

func (m *MemoryBufferPersistence) LoadState() ([]byte, error) {
	return m.state, nil
}
