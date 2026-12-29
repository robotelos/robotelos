---
title: "Teach an agent the words of your company"
linkTitle: "Teach your words"
description: "Add a short glossary to the prompt of an agent, so that it understands words that mean something special at your company."
weight: 9
---

Every company has words of its own. At one trading house an "A customer" is somebody who pays on time, not somebody who buys a lot. An agent cannot know that. It says that it does not know, or it answers with the usual meaning, which is worse because nobody notices.

You fix this with a short glossary in the **prompt** of the agent. It needs no extra service and no tool.

## Before you start

You have an agent and its prompt as files, as in [Create your first agent](/docs/getting-started/create-your-first-agent/).

## Step 1: Pick the words

Take only words that a new colleague would ask about:

- words you invented, such as "green ticket";
- everyday words with a meaning of their own at your company, such as "guardian" or "quiet day".

Leave out words that mean at your company what they mean everywhere. Every term costs space in each request, about 35 tokens in our measurement, so keep the list short. We measured with nine terms, not with long lists.

## Step 2: Write one line for each word

Put the glossary at the end of the prompt, under a heading that says what it is:

```yaml
apiVersion: robotelos.io/v1
kind: Prompt
metadata:
  name: support-prompt
spec:
  type: chat
  content: |
    You answer the questions of the employees of a trading house.

    What words mean at our company:
    - A customer (A-Kunde, client A): A customer who paid every bill on time for two years. How much they buy does not matter. An A customer gets a house credit.
    - house credit (Hauskredit, crédit maison): An amount that is taken off the next bill. No money is lent. A house credit has to be approved by a partner.
    - guardian (Pate, parrain): The employee who looks after an A customer.
```

A line has three parts:

1. **The word**, with the words people use for it in other languages in brackets.
2. **What it means**, in one or two sentences. Say also what it does *not* mean when people could take it for the usual thing.
3. **How it relates to other words of the list**, as full sentences: who approves it, who gets it, what belongs to it.

If people often ask something that joins two of these sentences, write the answer down as a sentence of its own, for example "The house credit of an A customer has to be approved by a partner." A small model often fails to join two sentences by itself. We expect this to help, but have not measured it.

{{% alert title="A glossary explains, it does not protect" color="warning" %}}
"Has to be approved by a partner" tells the agent how your company works. It does not enforce it. Use [approvals](/docs/concepts/approvals/) for that. Do not put secrets into a glossary either: the agent may repeat it to anybody who talks to it.
{{% /alert %}}

## Step 3: Apply it and publish a version

```bash
robotelos apply -f prompt.yaml
robotelos apply -f support.yaml   # the agent now points at the new version of its prompt
```

A change of the prompt does not reach a version that is already published. Publish a new one and roll it out as in [Ship an agent](/docs/operate/ship-an-agent/).

## Step 4: Check it with real questions

Ask the agent in `dev` a handful of questions that only somebody from your company can answer, and a few that need no glossary, to see that the rest stays as it was. For the example above:

- "Mr Vogt buys a lot but often pays late. Is he an A customer?" The answer is no.
- "Who has to say yes to a house credit?" A partner.
- "How long does a house credit last?" The glossary does not say. The agent should say that it does not know.

## What to expect

We measured this with `qwen3:8b`, a small model, and 30 questions about two invented companies, each asked three times:

| | Right answers |
|---|---|
| Without a glossary | 18 of 90 |
| With a glossary in the prompt | 66 of 90 |
| With a glossary, only the questions that join two relations | 27 of 48 |

Your model and your words will give other numbers. The details are in section 3.63 of the [scenario document](https://github.com/robotelos/robotelos/blob/main/docs/architecture/robotelos-agent/ROBOTELOS-AGENT-E2E-SCENARIOS.md), and `robotelos-eval glossary` repeats the measurement.

## Next steps

- **Ship the change:** [Ship an agent from draft to production](/docs/operate/ship-an-agent/).
- **Test it with simulated people:** [Your first scenario](/docs/test/first-scenario/).
- **Make sure that nothing happens without a yes:** [Approvals](/docs/concepts/approvals/).
