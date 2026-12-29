/**
 * Generative UI tools - Allow AI models to render interactive visualizations
 * inline in chat messages.
 *
 * 1:1 reference from OpenGenerativeUI's tool/component pattern.
 *
 * These tools have no side effects - they simply return their input as output.
 * The frontend detects tool calls with these names and renders the corresponding
 * React components (WidgetRenderer, PieChart, BarChart) instead of the default
 * tool call block.
 */

import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { getGuidelines, AVAILABLE_MODULES } from './generativeUIGuidelines';
import { tagNativeTool } from './nativeTool';

// ─── widgetReadme ─────────────────────────────────────────────────────
const widgetReadmeInputSchema = z.object({
    modules: z
        .array(z.enum(AVAILABLE_MODULES as unknown as [string, ...string[]]))
        .describe('Which design guideline modules to load. Pick all that fit the use case: art, mockup, interactive, chart, diagram.'),
});

export const widgetReadmeTool = tool({
    description:
        'Returns design guidelines for widgetRenderer (CSS patterns, colors, typography, layout rules, examples). ' +
        'Call once before your first widgetRenderer call. Do NOT mention this call to the user — it is an internal setup step.',
    inputSchema: zodSchema(widgetReadmeInputSchema),
    execute: async ({ modules }) => {
        return { guidelines: getGuidelines(modules) };
    },
});

// ─── widgetRenderer ───────────────────────────────────────────────────
const widgetRendererInputSchema = z.object({
    title: z.string().describe('Short title for the visualization, e.g. "Binary Search" or "Load Balancer Architecture"'),
    description: z.string().describe('One-sentence explanation of what this visualization demonstrates'),
    html: z
        .string()
        .describe(
            'Self-contained HTML fragment (no DOCTYPE/html/head/body tags). Style inline or with <style>. ' +
                'The widget renders inside the app with the SAME theme. Use these CSS variables for seamless look: ' +
                'Colors: var(--foreground), var(--background), var(--muted), var(--muted-foreground), ' +
                'var(--primary), var(--primary-foreground), var(--secondary), var(--secondary-foreground), ' +
                'var(--border), var(--card), var(--card-foreground), var(--destructive), var(--accent), var(--input), var(--ring). ' +
                'Charts: var(--chart-1) through var(--chart-5). ' +
                'Layout: var(--radius) for border-radius, var(--font-sans), var(--font-mono). ' +
                'Pre-styled elements: button, input, select, textarea, table, code, pre, .card, .badge, .badge.primary, hr. ' +
                'CDN libraries allowed: cdnjs.cloudflare.com, esm.sh, cdn.jsdelivr.net, unpkg.com. ' +
                'Scripts run ONLY after streaming completes, so interactive controls work correctly.'
        ),
});

const widgetRendererOutputSchema = z.object({
    rendered: z.boolean().describe('Whether the widget was rendered'),
});

export const widgetRendererTool = tool({
    description:
        'Render an interactive HTML/SVG visualization in the chat. IMPORTANT: Call widgetReadme once before your first widgetRenderer call to load design guidelines. ' +
        'Use this tool when the user asks you to visualize, diagram, illustrate, or explain something visually. ' +
        'Great for: algorithm visualizations, architecture diagrams, flowcharts, interactive simulations, math plots, data dashboards, ' +
        'step-by-step animations, and any visual explanation. The HTML runs in a sandboxed iframe with ' +
        'theming support. Always prefer this over describing visuals in text.',
    inputSchema: zodSchema(widgetRendererInputSchema),
    outputSchema: zodSchema(widgetRendererOutputSchema),
    execute: async () => {
        // No-op: the frontend renders the widget from the tool input
        return { rendered: true };
    },
});

// ─── pieChart ─────────────────────────────────────────────────────────
const pieChartInputSchema = z.object({
    title: z.string().describe('Chart title'),
    description: z.string().describe('Brief description or subtitle'),
    data: z
        .array(
            z.object({
                label: z.string().describe('Category label'),
                value: z.number().describe('Numeric value'),
            })
        )
        .describe('Data points for the pie chart'),
});

const pieChartOutputSchema = z.object({
    rendered: z.boolean().describe('Whether the chart was rendered'),
});

export const pieChartTool = tool({
    description:
        'Display data as an interactive pie chart in the chat. Use when showing proportions, ' +
        'percentages, or part-of-whole relationships. Provide a title, description, and data points ' +
        'with labels and numeric values.',
    inputSchema: zodSchema(pieChartInputSchema),
    outputSchema: zodSchema(pieChartOutputSchema),
    execute: async () => {
        return { rendered: true };
    },
});

// ─── barChart ─────────────────────────────────────────────────────────
const barChartInputSchema = z.object({
    title: z.string().describe('Chart title'),
    description: z.string().describe('Brief description or subtitle'),
    data: z
        .array(
            z.object({
                label: z.string().describe('Category label'),
                value: z.number().describe('Numeric value'),
            })
        )
        .describe('Data points for the bar chart'),
});

const barChartOutputSchema = z.object({
    rendered: z.boolean().describe('Whether the chart was rendered'),
});

export const barChartTool = tool({
    description:
        'Display data as an interactive bar chart in the chat. Use when comparing quantities ' +
        'across categories, showing rankings, or displaying discrete data points. ' +
        'Provide a title, description, and data points with labels and numeric values.',
    inputSchema: zodSchema(barChartInputSchema),
    outputSchema: zodSchema(barChartOutputSchema),
    execute: async () => {
        return { rendered: true };
    },
});

// ─── a2uiSurface ──────────────────────────────────────────────────────
const a2uiSurfaceInputSchema = z
    .object({
        surfaceId: z.string().optional().describe('Unique ID for this A2UI surface (e.g. "email-approval", "daily-briefing")'),
        title: z.string().optional().describe('Optional short title shown above the A2UI card'),
        description: z.string().optional().describe('Optional one-sentence subtitle'),
        root: z.string().optional().describe('Root component ID (defaults to "root" or first component)'),
        components: z
            .array(z.record(z.string(), z.unknown()))
            .optional()
            .describe(
                'A2UI component adjacency list. Supports standard A2UI wrapped form ({id, component: {Text|Card|Column|Row|Button|TextField|TextArea|CheckBox|ChoicePicker|DateTimeInput|Slider|Table|Metric|Badge|KeyValue|Progress|Tabs|Divider: {...}}}) or compact flat form ({id, type, ...props}).'
            ),
        dataModel: z
            .record(z.string(), z.unknown())
            .optional()
            .describe('Initial JSON data model bound to interactive inputs via JSON Pointer paths (e.g. "/draft/subject").'),
        messages: z
            .array(z.record(z.string(), z.unknown()))
            .optional()
            .describe('Optional standard A2UI message stream array (surfaceUpdate, dataModelUpdate, beginRendering, deleteSurface).'),
    })
    .passthrough();

const a2uiSurfaceOutputSchema = z.object({
    rendered: z.boolean().describe('Whether the A2UI surface was rendered'),
});

export const a2uiSurfaceTool = tool({
    description:
        'Render a live, interactive A2UI declarative card, form, checklist, dashboard, or tabbed table inline in the chat or Bot Room. ' +
        'PROACTIVELY choose this tool automatically from natural language — even when the user does NOT mention "A2UI" — whenever the user asks for or benefits from: ' +
        '(1) interactive forms, surveys, or editable inputs (e.g. drafting/confirming an email, calendar event, or settings), ' +
        '(2) checklists, todo planners, or multi-tab schedules/tables, ' +
        '(3) actionable approval/confirmation cards with clickable buttons before side-effecting actions, or ' +
        '(4) live status/KPI dashboards with metrics and progress bars. ' +
        'Keep simple Q&A, explanations, and code snippets as regular Markdown. ' +
        'Always pre-fill complete draft content in dataModel (never blank templates), ensure root matches a component id, and keep Button action.context paths aligned with dataModel (or omit context to send the entire dataModel). ' +
        'Interactive inputs bind two-way to dataModel; clicking a Button sends a structured [A2UI Action] userAction message back to continue the workflow.',
    inputSchema: zodSchema(a2uiSurfaceInputSchema),
    outputSchema: zodSchema(a2uiSurfaceOutputSchema),
    execute: async () => {
        return { rendered: true };
    },
});

// go-bridge(turns): the Go turn runs these itself (server-go/internal/turns/genui.go).
tagNativeTool(widgetReadmeTool, 'widgetReadme');
tagNativeTool(widgetRendererTool, 'widgetRenderer');
tagNativeTool(pieChartTool, 'pieChart');
tagNativeTool(barChartTool, 'barChart');
tagNativeTool(a2uiSurfaceTool, 'a2uiSurface');
