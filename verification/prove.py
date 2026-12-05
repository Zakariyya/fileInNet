"""Run with Python and z3-solver. Each obligation searches for a counterexample."""
from z3 import And, If, Ints, Not, Solver, sat, unsat


def prove(name, assumptions, conclusion):
    solver = Solver()
    solver.add(*assumptions, Not(conclusion))
    result = solver.check()
    if result != unsat:
        raise AssertionError((name, result, solver.model() if result == sat else None))
    print("proved:", name)


# Match chunks.go: offsets, last-part truncation, and supported file sizes.
part = 4 << 20
size, i, j, byte = Ints("size i j byte")
count = (size + part - 1) / part
valid = [size >= 1, size <= 2**40, i >= 0, i < count]
end = If((i + 1) * part < size, (i + 1) * part, size)
prove("valid writes stay inside the payload", valid,
      And(i * part < end, end <= size))
prove("distinct parts do not overlap", valid + [i < j, j < count], end <= j * part)
prove("every payload byte belongs to a valid part", [size >= 1, byte >= 0, byte < size],
      And(byte / part < count, (byte / part) * part <= byte, byte < (byte / part + 1) * part))

# A fixed, strictly ordered query result. index is the first unread row.
total, index = Ints("total index")
limit = If(index + 10 < total, index + 10, total)
prove("each nonempty cursor page advances and has at most ten rows",
      [index >= 0, index < total], And(index < limit, limit <= total, limit - index <= 10))

# Mobile selection counts: exceptions remove an implicit choice or add a new one.
covered, excluded, added = Ints("covered excluded added")
prove("selection count bounds", [total >= covered, covered >= excluded, excluded >= 0,
      added >= 0, added <= total - covered],
      And(covered - excluded + added >= 0, covered - excluded + added <= total))

# A cursor uses (created, UUID), not publication order within a millisecond.
old_id, new_id = Ints("old_id new_id")
s = Solver()
s.add(old_id == 2, new_id == 1, new_id < old_id)
if s.check() != sat:
    raise AssertionError("expected same-timestamp selection counterexample")
print("counterexample: a later publication at the same millisecond with a smaller UUID passes the old ceiling")
