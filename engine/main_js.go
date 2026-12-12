package main

import (
	"encoding/json"
	"syscall/js"
)

func main() {
	js.Global().Set("hotelEngine", js.FuncOf(func(_ js.Value, args []js.Value) any {
		var q Request
		if len(args) != 1 || json.Unmarshal([]byte(args[0].String()), &q) != nil {
			return `{"error":"Ошибка данных."}`
		}
		data, _ := json.Marshal(run(q))
		return string(data)
	}))
	select {}
}
