package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/urfave/cli/v3"

	"github.com/fclairamb/solidping/server/pkg/cli/output"
	"github.com/fclairamb/solidping/server/pkg/client"
)

// discoveryChecksListAction lists discovered (suggested) checks.
//
//nolint:cyclop // CLI parameter parsing and table formatting
func discoveryChecksListAction(ctx context.Context, cmd *cli.Command) error {
	cliCtx, err := NewCLIContext(cmd)
	if err != nil {
		return err
	}

	apiClient, err := cliCtx.APIHelper.GetClient(ctx)
	if err != nil {
		return cliCtx.HandleAuthError(err)
	}

	params := &client.ListDiscoveredChecksParams{}
	if jobUID := cmd.String("job-uid"); jobUID != "" {
		params.JobUid = &jobUID
	}
	if group := cmd.String("group"); group != "" {
		params.Group = &group
	}
	if source := cmd.String("source"); source != "" {
		params.Source = &source
	}
	if cmd.IsSet("promoted") {
		promoted := cmd.Bool("promoted")
		params.Promoted = &promoted
	}

	resp, err := apiClient.ListDiscoveredChecksWithResponse(ctx, cliCtx.GetOrg(), params)
	if err != nil {
		return cliCtx.HandleError("Failed to list discovered checks", err)
	}

	if resp.StatusCode() != 200 || resp.JSON200 == nil {
		return cliCtx.HandleStatusError("Failed to list discovered checks", resp.StatusCode())
	}

	if !cliCtx.IsText() {
		return cliCtx.Outputter.Print(resp.JSON200)
	}

	if resp.JSON200.Data == nil || len(*resp.JSON200.Data) == 0 {
		output.PrintMessage(os.Stdout, "No discovered checks")
		return nil
	}

	tbl := output.NewTable(os.Stdout)
	tbl.AppendHeader(table.Row{colUID, colType, "GROUP", colName, "PROMOTED"})

	for i := range *resp.JSON200.Data {
		discovered := &(*resp.JSON200.Data)[i]
		promoted := "no"
		if discovered.PromotedToCheckUid != nil && *discovered.PromotedToCheckUid != "" {
			promoted = boolYes
		}
		tbl.AppendRow(table.Row{
			derefStr(discovered.Uid),
			derefStr(discovered.Type),
			derefStr(discovered.GroupLabel),
			derefStr(discovered.Name),
			promoted,
		})
	}

	tbl.Render()

	return nil
}

// discoveryChecksPromoteAction promotes discovered checks into real checks.
func discoveryChecksPromoteAction(ctx context.Context, cmd *cli.Command) error {
	cliCtx, err := NewCLIContext(cmd)
	if err != nil {
		return err
	}

	if cmd.Args().Len() < 1 {
		return cli.Exit("Error: at least one discovered-check UID is required", 5)
	}

	body := client.PromoteDiscoveredChecksJSONRequestBody{
		Uids: cmd.Args().Slice(),
	}

	apiClient, err := cliCtx.APIHelper.GetClient(ctx)
	if err != nil {
		return cliCtx.HandleAuthError(err)
	}

	resp, err := apiClient.PromoteDiscoveredChecksWithResponse(ctx, cliCtx.GetOrg(), body)
	if err != nil {
		return cliCtx.HandleError("Failed to promote checks", err)
	}

	if resp.StatusCode() != 201 || resp.JSON201 == nil {
		return cliCtx.HandleStatusError("Failed to promote checks", resp.StatusCode())
	}

	if !cliCtx.IsText() {
		return cliCtx.Outputter.Print(resp.JSON201)
	}

	created := 0
	if resp.JSON201.Data != nil {
		created = len(*resp.JSON201.Data)
	}

	output.PrintSuccess(os.Stdout, fmt.Sprintf("Promoted %d check(s)", created))

	return nil
}

// discoveryChecksDismissAction dismisses a discovered check.
func discoveryChecksDismissAction(ctx context.Context, cmd *cli.Command) error {
	cliCtx, err := NewCLIContext(cmd)
	if err != nil {
		return err
	}

	if cmd.Args().Len() < 1 {
		return cli.Exit("Error: discovered-check UID is required", 5)
	}

	uid := cmd.Args().Get(0)

	apiClient, err := cliCtx.APIHelper.GetClient(ctx)
	if err != nil {
		return cliCtx.HandleAuthError(err)
	}

	resp, err := apiClient.DismissDiscoveredCheckWithResponse(ctx, cliCtx.GetOrg(), uid)
	if err != nil {
		return cliCtx.HandleError("Failed to dismiss check", err)
	}

	if resp.StatusCode() != 200 && resp.StatusCode() != 204 {
		return cliCtx.HandleStatusError("Failed to dismiss check", resp.StatusCode())
	}

	output.PrintSuccess(os.Stdout, "Dismissed discovered check "+uid)

	return nil
}
