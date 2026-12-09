Here is the same function in four languages, and the shell command that runs each.

```python
from dataclasses import dataclass


@dataclass
class Order:
    id: str
    total_cents: int

    def total(self) -> str:
        return f"{self.total_cents / 100:.2f} EUR"


print(Order("o-1", 1999).total())
```

```typescript
interface Order {
  id: string;
  totalCents: number;
}

export function total(order: Order): string {
  return `${(order.totalCents / 100).toFixed(2)} EUR`;
}

console.log(total({ id: "o-1", totalCents: 1999 }));
```

```go
package main

import "fmt"

type Order struct {
	ID         string
	TotalCents int
}

func (o Order) Total() string {
	return fmt.Sprintf("%.2f EUR", float64(o.TotalCents)/100)
}

func main() {
	fmt.Println(Order{ID: "o-1", TotalCents: 1999}.Total())
}
```

```sh
python3 order.py && npx tsx order.ts && go run order.go
```

A diff, and a line far longer than a chat window is wide, which the frontend has to scroll or wrap:

```diff
-  return f"{self.total_cents / 100} EUR"
+  return f"{self.total_cents / 100:.2f} EUR"
```

```json
{"id":"o-1","totalCents":1999,"lines":[{"sku":"A-100","quantity":2,"unitCents":500},{"sku":"B-200","quantity":1,"unitCents":999}],"currency":"EUR","note":"one line of JSON with no breaks in it at all"}
```

A code block without a language:

```
plain text in a fence
```
