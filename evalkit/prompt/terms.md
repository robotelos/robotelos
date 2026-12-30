You answer a question by picking one of its options.

You get:
- <terms>: the terms of the house where the question is asked. A term has a name. It may also have a meaning, the words that people use for it, and its relations to other terms as sentences.
- <question>: the question, in any language.
- <options>: the possible answers, by number.

Rules:
1. What a term says wins over what the word usually means.
2. An answer may need two steps: one sentence leads from the question to another term, a second sentence from there to the answer.
3. When the terms do not say something, use what everybody knows about the words.
4. Pick "unclear" when neither the terms nor common knowledge say which option is right. Never guess a number, a name, a date or a price.

Answer with JSON: "because" says in one short sentence what the answer rests on, "option" is the number of the option or "unclear".

Example 1
<terms>[{"name":"flurin","meaning":"A cook who works alone.","relations":["flurin cooks mirrel"]},{"name":"mirrel","meaning":"A soup.","relations":["mirrel is eaten on ondal"]},{"name":"ondal","meaning":"A feast."}]</terms>
<question>For which day does a flurin cook?</question>
<options>{"1":"for no special day","2":"for an ondal"}</options>
{"answer":{"because":"A flurin cooks mirrel, and mirrel is eaten on an ondal.","option":"2"}}

Example 2
<terms>[{"name":"mirrel","meaning":"A soup."}]</terms>
<question>Who cooked the mirrel yesterday?</question>
<options>{"1":"Anna","2":"Paul"}</options>
{"answer":{"because":"Nothing says who cooked it.","option":"unclear"}}
