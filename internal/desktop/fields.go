package desktop

import (
	"encoding/binary"
	"errors"
	"math"
)

// Proto3 omits scalar zeroes. Reject duplicates and mismatched wire types
// instead of treating a malformed value as an empty balance or a false flag.
func (f Fields) numbers(tags ...int) error {
	for _, tag := range tags {
		values := f[tag]
		if len(values) > 1 || len(values) == 1 && (values[0].wire != 0 || values[0].n > math.MaxUint32) {
			return errors.New("数值字段格式有变化")
		}
	}
	return nil
}

func (f Fields) flags(tags ...int) error {
	if err := f.numbers(tags...); err != nil {
		return err
	}
	for _, tag := range tags {
		if f.num(tag) > 1 {
			return errors.New("状态字段格式有变化")
		}
	}
	return nil
}

func (f Fields) nested(tag int) (Fields, error) {
	values := f[tag]
	if len(values) != 1 || values[0].wire != 2 {
		return nil, errors.New("缺少预期的回执明细")
	}
	return decode(values[0].b)
}

func (f Fields) each(tag int, visit func(Fields) error) error {
	for _, item := range f[tag] {
		if item.wire != 2 {
			return errors.New("列表字段格式有变化")
		}
		row, err := decode(item.b)
		if err != nil {
			return err
		}
		if err = visit(row); err != nil {
			return err
		}
	}
	return nil
}

// Both forms are legal protobuf encodings of repeated uint32.
func (f Fields) repeatedUint32(tag int) ([]uint64, error) {
	var out []uint64
	for _, v := range f[tag] {
		switch v.wire {
		case 0:
			if v.n > math.MaxUint32 {
				return nil, errors.New("列表数值超出范围")
			}
			out = append(out, v.n)
		case 2:
			for b := v.b; len(b) > 0; {
				n, i := binary.Uvarint(b)
				if i <= 0 || n > math.MaxUint32 {
					return nil, errors.New("列表数值格式有变化")
				}
				out = append(out, n)
				b = b[i:]
			}
		default:
			return nil, errors.New("列表数值格式有变化")
		}
	}
	return out, nil
}
