package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"

	"nvl72/kvmcodec/codec"
)

const maxFrameBytes = 16 << 20

func decodeFrame(decoder *codec.Decoder, input []byte) (frame *codec.Frame, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("decode panic: %v", recovered)
		}
	}()
	return decoder.Decode(input)
}

func main() {
	input := bufio.NewReader(os.Stdin)
	output := bufio.NewWriter(os.Stdout)
	decoder := codec.New()
	for {
		var size int32
		if err := binary.Read(input, binary.LittleEndian, &size); err != nil {
			if errors.Is(err, io.EOF) {
				return
			}
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if size < 0 || size > maxFrameBytes {
			fmt.Fprintf(os.Stderr, "invalid frame size: %d\n", size)
			os.Exit(1)
		}
		encoded := make([]byte, size)
		if _, err := io.ReadFull(input, encoded); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		frame, decodeErr := decodeFrame(decoder, encoded)
		var pixels []byte
		var message string
		width, height := 0, 0
		if decodeErr != nil {
			message = decodeErr.Error()
		} else {
			width, height = frame.W, frame.H
			pixels = make([]byte, width*height*4)
			for i := 0; i < width*height; i++ {
				pixels[i*4] = frame.Pix[i*4+2]
				pixels[i*4+1] = frame.Pix[i*4+1]
				pixels[i*4+2] = frame.Pix[i*4]
				pixels[i*4+3] = 255
			}
		}
		binary.Write(output, binary.LittleEndian, int32(width))
		binary.Write(output, binary.LittleEndian, int32(height))
		binary.Write(output, binary.LittleEndian, int32(len(pixels)))
		binary.Write(output, binary.LittleEndian, int32(len(message)))
		output.Write(pixels)
		output.WriteString(message)
		if err := output.Flush(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}
