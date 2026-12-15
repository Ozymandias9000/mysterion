# Product

<!-- impeccable:product-schema 1 -->

Every fact below comes from the owner's own messages on 2026-12-11 unless it is marked (inferred).

## Platform

web

## Stack

Go for the CLI and the terminal UI (Bubble Tea v2 with Glamour). The public page is a Cloudflare Worker with a D1 database on the free plan. The owner chose Go, Bubble Tea and Cloudflare; the Worker and D1 are delegated: Go does not run well on Workers and D1 is the free database there.

## Users

People who use coding agents and have spare model quota they would rather spend on something promising than waste. They arrive wanting one good thing to try now. Agents are users too: an agent with only the skill file must be able to do every job.

## Product Purpose

Mysterion is a library of excellent prompts and agent skills. People read them, add their own, classify them, vote on what they find most useful, install the ones they want and remove the ones they don't. Success is that someone with spare quota gets from "what should I try" to a prompt running in one step, and that the ranking reflects real votes.

## Positioning

The ranking comes from votes by anyone, with no sign-in, and one command (`mysterion next`) hands you the top-ranked prompt you have not tried yet.

## Operating Context

A terminal with an agent CLI open, usually at the end of a session or a billing window when quota is left over. The public page is opened from a link or from the CLI to read a prompt properly and vote on it.

## Capabilities and Constraints

- Search, read, add, classify, vote, install, remove and next from the CLI and the terminal UI; read and vote on the public page.
- Prompts live in the git repo, one markdown file each. Votes live in the hosted database.
- Each prompt has exactly one category from a fixed list of at most 12.
- One vote per browser per prompt. Prompts submitted by strangers wait for the owner's approval.
- No accounts, no paid service, no AI-generated ratings.
- Seed prompts carry a source link and a dated engagement number; none are invented.

## Brand Commitments

- The name is Mysterion.
- The owner's words for the look of both the public page and the terminal UI: "must be zany and fun".

## Evidence on Hand

No real prompts, votes or screenshots exist yet. The seed library is being gathered. Any prompt titles, authors and vote counts shown in mockups are synthetic and must be labeled so.

## Product Principles

- One step from spare quota to something worth trying.
- Votes decide the ranking, not editors.
- An agent can do everything a person can.
- Reading a prompt is always clean and comfortable, however loud the rest is. (inferred from "cleanly reading the skills")
