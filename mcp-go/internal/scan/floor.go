package scan

import "embed"

//go:embed floor/en.child_safety.txt floor/en.sexual.txt floor/he.child_safety.txt floor/he.sexual.txt
var floorFiles embed.FS

// Floor returns the four embedded lists in fixed language and category order.
func Floor() ([]List, error) { return loadFloor(floorFiles.ReadFile) }

func loadFloor(readFile func(name string) ([]byte, error)) ([]List, error) {
	lists := make([]List, 0, 4)
	for _, name := range []string{"en.child_safety.txt", "en.sexual.txt", "he.child_safety.txt", "he.sexual.txt"} {
		data, err := readFile("floor/" + name)
		if err != nil {
			return nil, err
		}
		list, ok, err := ParseList(name, data)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, Error("scan: embedded list has no terms")
		}
		lists = append(lists, list)
	}
	return lists, nil
}
