# A heading of level one

Plain text, then **bold**, *italic*, ***both***, ~~struck through~~ and `inline code`. A [link to example.com](https://example.com) and an autolink: <https://example.com/path?q=1>.

## Lists

1. The first step
2. The second step, with a list inside it:
   - a bullet
   - a bullet with **bold** in it
     - and one more level
3. The third step

- [x] a task that is done
- [ ] a task that is open

## A table

| model | tokens per second | streams |
|:------|------------------:|:-------:|
| liar-lorem | 20 | yes |
| liar-slow | 2 | yes |
| liar-empty | 20 | yes |

## A quote

> A block quote that runs long enough to wrap onto a second line in a narrow chat window, so the
> frontend has to keep the quote bar beside both lines.
>
> > And a quote inside the quote.

## Math

Inline math: $E = mc^2$ and $\sum_{i=1}^{n} i = \frac{n(n+1)}{2}$.

A block:

$$
\int_0^\infty e^{-x^2}\,dx = \frac{\sqrt{\pi}}{2}
$$

## Code

```python
def greet(name: str) -> str:
    return f"Hello, {name}!"
```

---

### A heading of level three

#### And of level four

The end, after a horizontal rule.
