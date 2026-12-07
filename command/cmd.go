package command

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/utils"
)

/*

This package is for creating a command registry such that user-entered command strings can be interpreted and produce effects in the game.
The main purpose is for enabling games to define a set of commands that players or testers can type in and have executed,
for testing or debugging the game.

Examples of commands:

"addgold 10" > adds gold to player inventory
"teleport someMapID" > teleports the player to the given map
*/

type CommandName string

type CommandRegistry struct {
	ctx      defs.GameContext
	Commands map[CommandName]Command
}

func NewCommandRegistry(ctx defs.GameContext) *CommandRegistry {
	reg := &CommandRegistry{
		ctx:      ctx,
		Commands: make(map[CommandName]Command),
	}

	reg.RegisterCommand(CmdAddGold{})

	return reg
}

func (reg *CommandRegistry) RegisterCommand(cmd Command) {
	name := cmd.Name()
	utils.PanicAssert(name != "", "name was empty")
	reg.Commands[name] = cmd
}

type Command interface {
	// the string that represents this command. should not have any spaces.
	Name() CommandName
	// the logic this command executes
	Execute(ctx defs.GameContext, args []string) (output []string, success bool)
	// a usage/help string
	Usage() []string
}

func (reg *CommandRegistry) Execute(input string) (output []string, success bool) {
	utils.PanicAssert(input != "", "input empty")
	fields := strings.Fields(input)
	utils.PanicAssert(len(fields) > 0, "no fields found?")

	// first, identify the command
	commandName := fields[0]
	cmd, found := reg.Commands[CommandName(commandName)]
	if !found {
		return []string{fmt.Sprintf("Command not recognized: %s", commandName)}, false
	}

	return cmd.Execute(reg.ctx, fields[1:])
}

type CmdAddGold struct{}

var _ Command = (*CmdAddGold)(nil)

func (cmd CmdAddGold) Name() CommandName {
	return "addgold"
}

func (cmd CmdAddGold) Usage() []string {
	return []string{
		"Usage: addgold <amount>",
	}
}

func (cmd CmdAddGold) Execute(ctx defs.GameContext, args []string) (output []string, success bool) {
	if len(args) == 0 {
		return cmd.Usage(), false
	}
	amount, err := strconv.Atoi(args[0])
	if err != nil {
		return []string{fmt.Sprintf("failed to parse amount: %s", err.Error())}, false
	}
	if amount <= 0 {
		return []string{fmt.Sprintf("invalid amount: %v", amount)}, false
	}
	ctx.AddGold(amount)
	return
}
