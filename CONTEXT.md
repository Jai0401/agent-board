# Agent Board

A single-screen Kanban view that organizes active AI coding sessions across multiple harnesses by the human attention they currently need.

## Core Concepts

**Harness**:
An external AI coding tool or environment (such as Antigravity or Claude Code) in which the user runs and converses with agents.
_Avoid_: Client, provider, IDE, runner

**Workspace**:
A local repository or project directory in which a Session operates, used to contextualize and filter Cards.
_Avoid_: Project, repo, folder, directory

**Session**:
A single top-level conversation or execution thread inside a Harness, tracked as one unit of work on the Board.
_Avoid_: Agent, chat, tab, thread, task

**Subagent**:
A child execution spawned by a Session, rolled up into its parent Session's Card rather than shown independently.
_Avoid_: Worker, child session, helper

**Board**:
The single-screen Kanban surface grouping active Sessions into Columns by their current Attention State.
_Avoid_: Dashboard, workspace, control plane

**Card**:
The visual representation of a single Session on the Board, occupying exactly one Column at a time.
_Avoid_: Ticket, issue, item, tile

**Adapter**:
A Harness-specific bridge that translates a Harness's native lifecycle signals into canonical Board events.
_Avoid_: Plugin, connector, driver, watcher

**Signal**:
A canonical lifecycle event emitted by an Adapter (such as turn start, tool activity, input request, or turn stop) that drives a Session's Attention State.
_Avoid_: Webhook, hook payload, notification, status update

## Attention States

**Working**:
A Session actively running model or tool steps with no human action required.
_Avoid_: In progress, running, busy

**Needs Input**:
A Session blocked mid-turn on an explicit user question, approval request, or error before it can continue.
_Avoid_: Waiting for response, blocked, stuck

**Needs Review**:
A Session whose turn has finished and returned control to the user for inspection.
_Avoid_: Ready for review, awaiting review, completed

**Done**:
A Session explicitly acknowledged by the user from Needs Review, aged out after inactivity, or recovered as stale after a Harness stops reporting.
_Avoid_: Idle, closed, finished, archived
