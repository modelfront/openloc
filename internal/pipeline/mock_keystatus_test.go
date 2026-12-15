package pipeline

// Helpers for the key-status writes in mock_querier_test.go.

func (m *mockQuerier) keyMatches(id, tenantID int64, ciphertext string) bool {
	m.keyMu.Lock()
	defer m.keyMu.Unlock()
	t, ok := m.vendorTokens[id]
	return ok && t.TenantID == tenantID && t.ApiKeyEncrypted == ciphertext
}

func (m *mockQuerier) setKeyStatus(id int64, status string) {
	m.keyMu.Lock()
	defer m.keyMu.Unlock()
	if m.keyStatus == nil {
		m.keyStatus = map[int64]string{}
	}
	m.keyStatus[id] = status
}

func (m *mockQuerier) keyStatusOf(id int64) string {
	m.keyMu.Lock()
	defer m.keyMu.Unlock()
	return m.keyStatus[id]
}
