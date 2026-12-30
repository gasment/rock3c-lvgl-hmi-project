package csslv

import "testing"

func TestUsesRow(t *testing.T) {
	for _, body := range []string{"return item?.status", "return key", "return list.length", "return index%2", "return () => item.color", "return [0].map(x=>list[key])"} {
		if !UsesRow("[[[ " + body + "; ]]]") {
			t.Error(body)
		}
	}
	for _, body := range []string{"return entity.attributes.key", "return 'item'", "const key=1;return key", "return [0].map(item=>item)", "/* index */ return 0", "return {list: 1}.list"} {
		if UsesRow("[[[ " + body + "; ]]]") {
			t.Error(body)
		}
	}
}
