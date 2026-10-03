package grader

import (
	"encoding/json"
	"math/rand"
)

// Present menyajikan soal untuk pengerjaan ujian. shuffleOptions=false mematikan pengacakan opsi
// (aturan efektif: pengacakan jadwal DAN content.shuffle_options soal tidak false). Untuk
// ordering, urutan tampil dijamin tidak sama dengan kunci: seed digeser sampai berbeda, dan bila
// tetap sama dipakai urutan konten tersimpan (yang dijamin ValidateQuestion tidak urut).
func Present(typeCode string, content, key json.RawMessage, seed int32, shuffleOptions bool) (json.RawMessage, error) {
	g, ok := Get(typeCode)
	if !ok {
		return nil, errorf("type_code", "jenis soal %s belum didukung", typeCode)
	}
	if !shuffleOptions {
		var obj map[string]any
		if err := json.Unmarshal(content, &obj); err != nil {
			return nil, errorf("content", "format tidak valid")
		}
		obj["shuffle_options"] = false
		var err error
		if content, err = Marshal(obj); err != nil {
			return nil, err
		}
	}
	out, err := g.PrepareForStudent(content, seed)
	if err != nil || typeCode != "ordering" {
		return out, err
	}
	var k order
	if json.Unmarshal(key, &k) != nil {
		return out, nil
	}
	for i := int32(1); i <= 20 && sameOrder(out, k.Order); i++ {
		if out, err = g.PrepareForStudent(content, seed+i); err != nil {
			return nil, err
		}
	}
	if sameOrder(out, k.Order) {
		return prepare(content, 0, func(map[string]any, *rand.Rand) {})
	}
	return out, nil
}

func sameOrder(content json.RawMessage, key []string) bool {
	var c orderingContent
	if json.Unmarshal(content, &c) != nil || len(c.Items) != len(key) {
		return false
	}
	for i, it := range c.Items {
		if it.ID != key[i] {
			return false
		}
	}
	return true
}
